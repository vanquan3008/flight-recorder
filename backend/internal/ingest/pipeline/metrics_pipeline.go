package pipeline

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/vanquan3008/tracepilot/internal/admission"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
)

const defaultMetricBatchTimeout = 5 * time.Second

type MetricsStoreFunc func(context.Context, []telemetry.MetricDataPoint) error

type MetricsPipeline struct {
	queue         *metricQueue
	byteBudget    *semaphore.Weighted
	projectBytes  *admission.Projects
	store         MetricsStoreFunc
	batchSize     int
	batchTimeout  time.Duration
	workers       int
	maxRetries    int
	metrics       *metrics.Registry
	maxQueued     int64
	waitGroup     sync.WaitGroup
	cancelWorkers context.CancelFunc
	startOnce     sync.Once
	shutdownOnce  sync.Once
	stateMu       sync.RWMutex
	closed        bool
	ready         atomic.Bool
	dropped       atomic.Int64
	queued        atomic.Int64
}

type MetricsPipelineConfig struct {
	QueueSize     int
	QueueMaxBytes int64
	BatchSize     int
	BatchTimeout  time.Duration
	Workers       int
	MaxRetries    int
	Metrics       *metrics.Registry
}

// metricBatch is one request's points, or the part of them that fits its project's budget.
type metricBatch struct {
	points         []telemetry.MetricDataPoint
	bytes          int64
	ack            chan metricResult
	releaseProject func()
}

// metricResult is what became of a batch: how many points can never be stored, or a failure that makes
// all of them worth retrying.
type metricResult struct {
	rejected int
	err      error
}

func NewMetricsPipeline(cfg MetricsPipelineConfig, store MetricsStoreFunc) *MetricsPipeline {
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 1024
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = 512
	}
	if cfg.Workers <= 0 {
		cfg.Workers = 2
	}
	if cfg.QueueMaxBytes <= 0 {
		cfg.QueueMaxBytes = 64 << 20
	}
	if cfg.BatchTimeout <= 0 {
		cfg.BatchTimeout = defaultMetricBatchTimeout
	}
	return &MetricsPipeline{
		queue:        newMetricQueue(cfg.QueueSize, cfg.Workers),
		byteBudget:   semaphore.NewWeighted(cfg.QueueMaxBytes),
		projectBytes: admission.NewProjects(cfg.QueueMaxBytes),
		store:        store,
		batchSize:    cfg.BatchSize,
		batchTimeout: cfg.BatchTimeout,
		workers:      cfg.Workers,
		maxRetries:   max(cfg.MaxRetries, 0),
		metrics:      cfg.Metrics,
		maxQueued:    int64(cfg.QueueSize) * int64(cfg.BatchSize),
	}
}

func (pipeline *MetricsPipeline) Start() {
	pipeline.startOnce.Do(func() {
		workerCtx, cancel := context.WithCancel(context.Background())
		pipeline.stateMu.Lock()
		defer pipeline.stateMu.Unlock()
		if pipeline.closed {
			cancel()
			return
		}
		pipeline.cancelWorkers = cancel
		pipeline.ready.Store(true)
		for range pipeline.workers {
			pipeline.waitGroup.Go(func() { pipeline.worker(workerCtx) })
		}
	})
}

// SubmitMetrics queues points and waits until storage has settled them. A request over its project's
// budget goes in parts, each stored before the next is queued. rejected counts the points that can
// never be stored; err means the rest is worth retrying.
func (pipeline *MetricsPipeline) SubmitMetrics(ctx context.Context, points []telemetry.MetricDataPoint) (persisted, rejected int, err error) {
	batches, rejected := pipeline.split(points)
	for _, batch := range batches {
		result := pipeline.submit(ctx, batch)
		if result.err != nil {
			return persisted, rejected, result.err
		}
		persisted += len(batch.points) - result.rejected
		rejected += result.rejected
	}
	return persisted, rejected, nil
}

// split cuts points into batches that each fit their project's budget, leaving out and counting any
// point too large to ever fit.
func (pipeline *MetricsPipeline) split(points []telemetry.MetricDataPoint) (batches []metricBatch, oversized int) {
	start, bytes := 0, int64(0)
	cut := func(end int) {
		if end > start {
			batches = append(batches, metricBatch{points: points[start:end], bytes: bytes, ack: make(chan metricResult, 1)})
		}
		start, bytes = end, 0
	}
	for index, point := range points {
		pointBytes, limit := estimateMetricBytes(point), pipeline.projectBytes.Limit(point.ProjectID)
		if pointBytes > limit {
			cut(index)
			start = index + 1
			oversized++
			continue
		}
		if bytes+pointBytes > limit || index-start == pipeline.batchSize ||
			points[start].ProjectID != point.ProjectID || points[start].EnvironmentID != point.EnvironmentID {
			cut(index)
		}
		bytes += pointBytes
	}
	cut(len(points))
	return batches, oversized
}

func (pipeline *MetricsPipeline) submit(ctx context.Context, batch metricBatch) metricResult {
	if err := ctx.Err(); err != nil {
		return metricResult{err: err}
	}
	if err := pipeline.admit(batch); err != nil {
		return metricResult{err: err}
	}
	select {
	case result := <-batch.ack:
		return result
	case <-ctx.Done():
		return metricResult{err: ctx.Err()}
	}
}

// admit reserves space for a batch and queues it, or does neither. It never waits: the sender retries.
func (pipeline *MetricsPipeline) admit(batch metricBatch) error {
	pipeline.stateMu.RLock()
	defer pipeline.stateMu.RUnlock()
	if !pipeline.ready.Load() {
		return ErrUnavailable
	}
	count := len(batch.points)
	if !pipeline.reservePoints(int64(count)) {
		return pipeline.refuse(count, "queue_full")
	}
	releaseProject, allowed := pipeline.projectBytes.TryAcquire(batch.points[0].ProjectID, batch.bytes)
	if !allowed {
		pipeline.releasePoints(int64(count))
		return pipeline.refuse(count, "project_bytes")
	}
	batch.releaseProject = releaseProject
	if !pipeline.byteBudget.TryAcquire(batch.bytes) {
		releaseProject()
		pipeline.releasePoints(int64(count))
		return pipeline.refuse(count, "queue_bytes")
	}
	if !pipeline.queue.push(batch) {
		pipeline.release(batch)
		return pipeline.refuse(count, "queue_full")
	}
	return nil
}

func (pipeline *MetricsPipeline) reservePoints(count int64) bool {
	for {
		queued := pipeline.queued.Load()
		if queued+count > pipeline.maxQueued {
			return false
		}
		if pipeline.queued.CompareAndSwap(queued, queued+count) {
			pipeline.metrics.AddMetricsQueueDepth(count)
			return true
		}
	}
}

func (pipeline *MetricsPipeline) releasePoints(count int64) {
	pipeline.queued.Add(-count)
	pipeline.metrics.AddMetricsQueueDepth(-count)
}

// refuse counts points turned away because the pipeline is full. Their sender retries them.
func (pipeline *MetricsPipeline) refuse(count int, reason string) error {
	pipeline.dropped.Add(int64(count))
	pipeline.metrics.ObserveMetricsDropped(count)
	return fmt.Errorf("%w: metrics %s", ErrOverloaded, reason)
}

func (pipeline *MetricsPipeline) Ready() bool { return pipeline.ready.Load() }

// DroppedTotal counts the points refused because the pipeline was full.
func (pipeline *MetricsPipeline) DroppedTotal() int64 { return pipeline.dropped.Load() }

// Shutdown stops admission and stores what is queued. When ctx ends first, the requests left over are
// failed so that their senders retry them.
func (pipeline *MetricsPipeline) Shutdown(ctx context.Context) error {
	pipeline.shutdownOnce.Do(func() {
		pipeline.stateMu.Lock()
		defer pipeline.stateMu.Unlock()
		pipeline.closed = true
		pipeline.ready.Store(false)
		pipeline.queue.close()
	})

	done := make(chan struct{})
	go func() {
		pipeline.waitGroup.Wait()
		close(done)
	}()
	if pipeline.cancelWorkers != nil {
		defer pipeline.cancelWorkers()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("drain %d metric point(s): %w", pipeline.queued.Load(), ctx.Err())
	}
}
