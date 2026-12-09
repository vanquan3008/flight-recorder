package pipeline

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

const (
	// storeAttempts is how often a batch is written before its failure is reported.
	storeAttempts = 3
	// scopeWriters bounds how many scopes of one batch a worker stores at a time.
	scopeWriters = 2
)

func (pipeline *Pipeline) worker(ctx context.Context) {
	for first := range pipeline.queue {
		pipeline.persist(ctx, pipeline.collect(ctx, first))
		if ctx.Err() != nil {
			pipeline.rejectRemaining(asUnavailable(ctx, ctx.Err()))
			return
		}
	}
}

// collect fills a batch until it is full, the flush interval passes, or the pipeline stops.
func (pipeline *Pipeline) collect(ctx context.Context, first item) []item {
	batch := append(make([]item, 0, pipeline.batchSize), first)
	timer := time.NewTimer(pipeline.flushInterval)
	defer timer.Stop()
	defer func() { pipeline.metrics.SetIngestionQueueDepth(len(pipeline.queue)) }()
	for len(batch) < pipeline.batchSize {
		select {
		case queued, open := <-pipeline.queue:
			if !open {
				return batch
			}
			batch = append(batch, queued)
		case <-timer.C:
			return batch
		case <-ctx.Done():
			return batch
		}
	}
	return batch
}

// persist stores each project and environment of a batch apart, so one that fails neither delays
// nor retries the others.
func (pipeline *Pipeline) persist(ctx context.Context, batch []item) {
	scopes := make(map[[2]string][]item)
	for _, queued := range batch {
		key := [2]string{queued.event.ProjectID, queued.event.EnvironmentID}
		scopes[key] = append(scopes[key], queued)
	}
	jobs := make(chan []item, len(scopes))
	for _, scope := range scopes {
		jobs <- scope
	}
	close(jobs)
	if len(scopes) == 1 {
		pipeline.persistScope(ctx, <-jobs)
		return
	}
	var writers sync.WaitGroup
	for range min(scopeWriters, len(scopes)) {
		writers.Go(func() {
			for scope := range jobs {
				pipeline.persistScope(ctx, scope)
			}
		})
	}
	writers.Wait()
}

// persistScope stores a batch and acknowledges every item in it. Batches mix events
// from many requests, so when storage rejects event content the batch is split
// until the invalid events are isolated; the rest still commit.
func (pipeline *Pipeline) persistScope(ctx context.Context, batch []item) {
	events := make([]telemetry.Event, len(batch))
	for index := range batch {
		events[index] = batch[index].event
	}
	storeError := pipeline.storeWithRetry(ctx, events)
	if errors.Is(storeError, telemetry.ErrInvalidEvent) && len(batch) > 1 {
		middle := len(batch) / 2
		pipeline.persistScope(ctx, batch[:middle])
		pipeline.persistScope(ctx, batch[middle:])
		return
	}
	if storeError == nil {
		pipeline.observeCommitted(events)
		if pipeline.onPersist != nil {
			pipeline.onPersist(events)
		}
	}
	storeError = asUnavailable(ctx, storeError)
	for _, queued := range batch {
		pipeline.settle(queued, storeError)
	}
}

// observeCommitted counts events as storage commits them, so those whose request was cancelled or
// failed elsewhere are counted too.
func (pipeline *Pipeline) observeCommitted(events []telemetry.Event) {
	logs, traces := 0, 0
	for index := range events {
		switch events[index].Signal {
		case telemetry.SignalLog:
			logs++
		case telemetry.SignalTrace:
			traces++
		}
	}
	pipeline.metrics.ObserveIngested("logs", logs)
	pipeline.metrics.ObserveIngested("traces", traces)
}

// asUnavailable blames a failure on the pipeline rather than on storage once its workers are stopped.
func asUnavailable(workerContext context.Context, storeError error) error {
	if storeError == nil || workerContext.Err() == nil {
		return storeError
	}
	return fmt.Errorf("%w: %w", ErrUnavailable, storeError)
}

// storeWithRetry retries temporary failures only; invalid content fails the
// same way on every attempt.
func (pipeline *Pipeline) storeWithRetry(ctx context.Context, events []telemetry.Event) (storeError error) {
	startedAt := time.Now()
	defer func() { pipeline.metrics.ObserveBatch(time.Since(startedAt), storeError != nil) }()
	for attempt := range storeAttempts {
		if attempt > 0 {
			retryDelay := time.NewTimer(retryBackoff(attempt - 1))
			select {
			case <-retryDelay.C:
			case <-ctx.Done():
				retryDelay.Stop()
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if attempt > 0 {
			pipeline.metrics.ObserveRetry()
		}
		batchContext, cancelBatch := context.WithTimeout(ctx, pipeline.batchTimeout)
		storeError = pipeline.store(batchContext, events)
		cancelBatch()
		if storeError == nil || errors.Is(storeError, telemetry.ErrInvalidEvent) || ctx.Err() != nil {
			return storeError
		}
	}
	return storeError
}

// retryBackoff doubles from 50ms and spreads each delay over its upper half.
func retryBackoff(attempt int) time.Duration {
	base := 50 * time.Millisecond << attempt
	return base/2 + time.Duration(rand.Int64N(int64(base/2)+1))
}

func (pipeline *Pipeline) rejectRemaining(reason error) {
	for queued := range pipeline.queue {
		pipeline.settle(queued, reason)
	}
}

// settle gives back everything an event reserved, then tells its request what became of it.
func (pipeline *Pipeline) settle(queued item, result error) {
	pipeline.releaseShared(queued.bytes)
	queued.releaseProject()
	queued.ack <- result
}
