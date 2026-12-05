package pipeline

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/vanquan3008/tracepilot/internal/admission"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
)

var ErrUnavailable = errors.New("ingestion pipeline unavailable")

// ErrOverloaded accompanies ErrUnavailable when capacity stayed exhausted, so callers can report
// overload separately from shutdown, storage failures, and cancelled requests.
var ErrOverloaded = errors.New("ingestion capacity exhausted")

type StoreFunc func(context.Context, []telemetry.Event) error

// Config contains the bounded-queue and batching settings for a Pipeline.
type Config struct {
	QueueSize      int
	QueueMaxBytes  int64
	BatchSize      int
	Workers        int
	EnqueueTimeout time.Duration
	BatchTimeout   time.Duration
	FlushInterval  time.Duration
}

type item struct {
	event          telemetry.Event
	ack            chan error
	bytes          int64
	releaseProject func()
}

type Pipeline struct {
	queue              chan item
	slotBudget         *semaphore.Weighted
	slotCapacity       int64
	byteBudget         *semaphore.Weighted
	projectBytes       *admission.Projects
	projectSlots       *admission.Projects
	maxBytes           int64
	inflightBytes      atomic.Int64
	inflightEvents     atomic.Int64
	enqueueTimeout     time.Duration
	batchSize          int
	batchTimeout       time.Duration
	flushInterval      time.Duration
	workers            int
	store              StoreFunc
	onPersist          func([]telemetry.Event)
	metrics            *metrics.Registry
	submitMutex        sync.RWMutex
	accepting          bool
	waitGroup          sync.WaitGroup
	cancelWorkers      context.CancelFunc
	admissionContext   context.Context
	cancelAdmissions   context.CancelFunc
	startOnce          sync.Once
	shutdownOnce       sync.Once
	shutdownMetricOnce sync.Once
	closed             bool
}

// New sizes the queue for QueueSize waiting events plus the batches workers hold
// while persisting. A queue slot stays reserved until its event is acknowledged,
// so admitted events never block on the channel.
func New(configuration Config, store StoreFunc, metricRegistry *metrics.Registry) *Pipeline {
	slotCapacity := int64(max(configuration.QueueSize, 1) + max(configuration.Workers, 0)*max(configuration.BatchSize, 0))
	admissionContext, cancelAdmissions := context.WithCancel(context.Background())
	return &Pipeline{
		queue:            make(chan item, slotCapacity),
		slotBudget:       semaphore.NewWeighted(slotCapacity),
		slotCapacity:     slotCapacity,
		byteBudget:       semaphore.NewWeighted(configuration.QueueMaxBytes),
		projectBytes:     admission.NewProjects(configuration.QueueMaxBytes),
		projectSlots:     admission.NewProjects(slotCapacity),
		maxBytes:         configuration.QueueMaxBytes,
		enqueueTimeout:   configuration.EnqueueTimeout,
		batchSize:        configuration.BatchSize,
		batchTimeout:     configuration.BatchTimeout,
		flushInterval:    configuration.FlushInterval,
		workers:          configuration.Workers,
		store:            store,
		metrics:          metricRegistry,
		admissionContext: admissionContext,
		cancelAdmissions: cancelAdmissions,
	}
}

func (pipeline *Pipeline) Start() {
	pipeline.startOnce.Do(func() {
		workerContext, cancelWorkers := context.WithCancel(context.Background())
		pipeline.submitMutex.Lock()
		if pipeline.closed {
			pipeline.submitMutex.Unlock()
			cancelWorkers()
			return
		}
		pipeline.cancelWorkers = cancelWorkers
		pipeline.accepting = true
		for range pipeline.workers {
			pipeline.waitGroup.Add(1)
			go pipeline.worker(workerContext)
		}
		pipeline.submitMutex.Unlock()
	})
}

func (pipeline *Pipeline) Ready() bool {
	pipeline.submitMutex.RLock()
	defer pipeline.submitMutex.RUnlock()
	return pipeline.accepting
}

func (pipeline *Pipeline) Shutdown(ctx context.Context) error {
	pipeline.shutdownOnce.Do(func() {
		pipeline.submitMutex.Lock()
		pipeline.accepting = false
		pipeline.cancelAdmissions()
		pipeline.closed = true
		close(pipeline.queue)
		pipeline.submitMutex.Unlock()
	})

	done := make(chan struct{})
	go func() {
		pipeline.waitGroup.Wait()
		close(done)
	}()
	select {
	case <-done:
		if pipeline.cancelWorkers != nil {
			pipeline.cancelWorkers()
		}
		pipeline.setQueueDepth(0)
		pipeline.setIngestionBytes(0)
		pipeline.setIngestionInflight(0)
		pipeline.observeShutdown("completed")
		return nil
	case <-ctx.Done():
		if pipeline.cancelWorkers != nil {
			pipeline.cancelWorkers()
		}
		pipeline.observeShutdown("timeout")
		return fmt.Errorf("drain %d event(s): %w", pipeline.inflightEvents.Load(), ctx.Err())
	}
}

// SetOnPersist registers an optional listener that receives batches of events after
// storage commits them successfully.
func (pipeline *Pipeline) SetOnPersist(listener func([]telemetry.Event)) {
	pipeline.onPersist = listener
}
