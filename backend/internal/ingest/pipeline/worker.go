package pipeline

import (
	"context"
	"errors"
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
	batch := make([]item, 0, pipeline.batchSize)
	for first := range pipeline.queue {
		batch = pipeline.collect(ctx, append(batch[:0], first))
		pipeline.persist(ctx, batch)
		// All scope writers have returned. Release payloads while the worker is idle.
		clear(batch)
		if ctx.Err() != nil {
			pipeline.rejectRemaining(ctx.Err())
			return
		}
	}
}

// collect fills a batch until it is full, the flush interval passes, or the pipeline stops.
func (pipeline *Pipeline) collect(ctx context.Context, batch []item) []item {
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

// persist keeps retries local to each project and environment.
func (pipeline *Pipeline) persist(ctx context.Context, batch []item) {
	if singleScope(batch) {
		pipeline.persistScope(ctx, batch)
		return
	}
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

// collect always returns at least the first queued item.
func singleScope(batch []item) bool {
	first := &batch[0].event
	for i := 1; i < len(batch); i++ {
		event := &batch[i].event
		if event.ProjectID != first.ProjectID || event.EnvironmentID != first.EnvironmentID {
			return false
		}
	}
	return true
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
	if storeError == nil && pipeline.onPersist != nil {
		pipeline.onPersist(events)
	}
	for _, queued := range batch {
		pipeline.settle(queued, storeError)
	}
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
