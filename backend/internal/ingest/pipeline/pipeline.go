// Package pipeline queues normalized telemetry within fixed budgets and stores it in batches. A request
// is acknowledged only after storage has committed its records.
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

var (
	// ErrUnavailable means the records were not stored and are worth retrying.
	ErrUnavailable = errors.New("ingestion pipeline unavailable")
	// ErrOverloaded is the ErrUnavailable of a pipeline that has no room left.
	ErrOverloaded = fmt.Errorf("%w: capacity exhausted", ErrUnavailable)
)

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
		defer pipeline.submitMutex.Unlock()
		if pipeline.closed {
			cancelWorkers()
			return
		}
		pipeline.cancelWorkers = cancelWorkers
		pipeline.accepting = true
		for range pipeline.workers {
			pipeline.waitGroup.Go(func() { pipeline.worker(workerContext) })
		}
	})
}

func (pipeline *Pipeline) Ready() bool {
	pipeline.submitMutex.RLock()
	defer pipeline.submitMutex.RUnlock()
	return pipeline.accepting
}

// Shutdown stops admission and stores what is queued. When ctx ends first, the events left over are
// failed so that their senders retry them.
func (pipeline *Pipeline) Shutdown(ctx context.Context) error {
	pipeline.shutdownOnce.Do(func() {
		pipeline.submitMutex.Lock()
		defer pipeline.submitMutex.Unlock()
		pipeline.accepting = false
		pipeline.closed = true
		pipeline.cancelAdmissions()
		close(pipeline.queue)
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
		pipeline.metrics.SetIngestionQueueDepth(0)
		pipeline.metrics.SetIngestionBytes(0)
		pipeline.metrics.SetIngestionInflight(0)
		pipeline.observeShutdown("completed")
		return nil
	case <-ctx.Done():
		pipeline.observeShutdown("timeout")
		return fmt.Errorf("drain %d event(s): %w", pipeline.inflightEvents.Load(), ctx.Err())
	}
}

func (pipeline *Pipeline) observeShutdown(outcome string) {
	pipeline.shutdownMetricOnce.Do(func() { pipeline.metrics.ObserveIngestionShutdown(outcome) })
}

// SetOnPersist registers an optional listener that receives batches of events after
// storage commits them successfully. It must be called before Start.
func (pipeline *Pipeline) SetOnPersist(listener func([]telemetry.Event)) {
	pipeline.onPersist = listener
}
