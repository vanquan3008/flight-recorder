package pipeline

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/vanquan3008/tracepilot/internal/admission"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
)

var errOversizedBatch = errors.New("metrics request exceeds the pipeline byte budget")

const defaultMetricBatchTimeout = 5 * time.Second

type MetricsStoreFunc func(context.Context, []telemetry.MetricDataPoint) error

type MetricsPipeline struct {
	queue         chan metricBatch
	byteBudget    *semaphore.Weighted
	projectBytes  *admission.Projects
	maxBytes      int64
	store         MetricsStoreFunc
	batchSize     int
	batchTimeout  time.Duration
	workers       int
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
	Metrics       *metrics.Registry
}

type metricBatch struct {
	points         []telemetry.MetricDataPoint
	bytes          int64
	ack            chan error
	releaseProject func()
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
		queue:        make(chan metricBatch, cfg.QueueSize),
		byteBudget:   semaphore.NewWeighted(cfg.QueueMaxBytes),
		projectBytes: admission.NewProjects(cfg.QueueMaxBytes),
		maxBytes:     cfg.QueueMaxBytes,
		store:        store,
		batchSize:    cfg.BatchSize,
		batchTimeout: cfg.BatchTimeout,
		workers:      cfg.Workers,
		metrics:      cfg.Metrics,
		maxQueued:    int64(cfg.QueueSize) * int64(cfg.BatchSize),
	}
}

func (p *MetricsPipeline) Start() {
	p.startOnce.Do(func() {
		workerCtx, cancel := context.WithCancel(context.Background())
		p.stateMu.Lock()
		defer p.stateMu.Unlock()
		if p.closed {
			cancel()
			return
		}
		p.cancelWorkers = cancel
		p.ready.Store(true)
		for i := 0; i < p.workers; i++ {
			p.waitGroup.Add(1)
			go p.worker(workerCtx)
		}
	})
}

func (p *MetricsPipeline) SubmitMetrics(ctx context.Context, points []telemetry.MetricDataPoint) (persisted, rejected int, err error) {
	if len(points) == 0 {
		return 0, 0, nil
	}
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	batch, admitError := p.admit(points)
	if errors.Is(admitError, errOversizedBatch) {
		return 0, len(points), nil
	}
	if admitError != nil {
		return 0, 0, admitError
	}
	select {
	case writeError := <-batch.ack:
		switch {
		case writeError == nil:
			return len(points), 0, nil
		case errors.Is(writeError, telemetry.ErrInvalidEvent):
			return 0, len(points), nil
		default:
			return 0, 0, writeError
		}
	case <-ctx.Done():
		return 0, 0, ctx.Err()
	}
}

func (p *MetricsPipeline) admit(points []telemetry.MetricDataPoint) (metricBatch, error) {
	p.stateMu.RLock()
	defer p.stateMu.RUnlock()
	if !p.ready.Load() {
		return metricBatch{}, ErrUnavailable
	}
	count := int64(len(points))
	if !p.reservePoints(count) {
		return metricBatch{}, p.reject(len(points), "queue_full", errors.New("metrics pipeline queue is full"))
	}
	var bytes int64
	for _, point := range points {
		bytes += estimateMetricBytes(point)
	}
	if bytes > p.projectBytes.Limit(points[0].ProjectID) {
		p.queued.Add(-count)
		return metricBatch{}, errOversizedBatch
	}
	releaseProject, allowed := p.projectBytes.TryAcquire(points[0].ProjectID, bytes)
	if !allowed {
		p.queued.Add(-count)
		return metricBatch{}, p.reject(len(points), "project_bytes", ErrUnavailable)
	}
	if !p.byteBudget.TryAcquire(bytes) {
		releaseProject()
		p.queued.Add(-count)
		return metricBatch{}, p.reject(len(points), "queue_bytes", errors.New("metrics pipeline byte budget is full"))
	}
	batch := metricBatch{points: points, bytes: bytes, ack: make(chan error, 1), releaseProject: releaseProject}
	select {
	case p.queue <- batch:
		return batch, nil
	default:
		releaseProject()
		p.byteBudget.Release(bytes)
		p.queued.Add(-count)
		return metricBatch{}, p.reject(len(points), "queue_full", errors.New("metrics pipeline queue is full"))
	}
}

func (p *MetricsPipeline) reservePoints(count int64) bool {
	for {
		queued := p.queued.Load()
		if queued+count > p.maxQueued {
			return false
		}
		if p.queued.CompareAndSwap(queued, queued+count) {
			return true
		}
	}
}

func (p *MetricsPipeline) reject(count int, reason string, cause error) error {
	p.dropped.Add(int64(count))
	if p.metrics != nil {
		p.metrics.ObserveRejected("metrics", reason, count)
	}
	return cause
}

func (p *MetricsPipeline) Ready() bool { return p.ready.Load() }

func (p *MetricsPipeline) DroppedTotal() int64 { return p.dropped.Load() }

func (p *MetricsPipeline) Shutdown(ctx context.Context) error {
	p.shutdownOnce.Do(func() {
		p.stateMu.Lock()
		p.closed = true
		p.ready.Store(false)
		close(p.queue)
		p.stateMu.Unlock()
	})

	done := make(chan struct{})
	go func() {
		p.waitGroup.Wait()
		close(done)
	}()

	select {
	case <-done:
		if p.cancelWorkers != nil {
			p.cancelWorkers()
		}
		return nil
	case <-ctx.Done():
		if p.cancelWorkers != nil {
			p.cancelWorkers()
		}
		return ctx.Err()
	}
}
