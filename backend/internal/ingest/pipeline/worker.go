package pipeline

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// storeAttempts is how often a batch is written before its failure is reported.
const storeAttempts = 3

// persistScope stores a batch and acknowledges every item in it. Batches mix events
// from many requests, so when storage rejects event content the batch is split
// until the invalid events are isolated; the rest still commit.
func (pipeline *Pipeline) persistScope(ctx context.Context, batch []item) {
	events := make([]telemetry.Event, len(batch))
	for index := range batch {
		events[index] = batch[index].event
	}
	pipeline.persistEvents(ctx, batch, events)
}

// Share the original event array across splits. Keep each half capacity-limited
// so appending in a store cannot overwrite the adjacent half.
func (pipeline *Pipeline) persistEvents(ctx context.Context, batch []item, events []telemetry.Event) (allInvalid bool) {
	storeError := pipeline.storeWithRetry(ctx, events)
	if errors.Is(storeError, telemetry.ErrInvalidEvent) && len(batch) > 1 {
		middle := len(batch) / 2
		leftInvalid := pipeline.persistEvents(ctx, batch[:middle], events[:middle:middle])
		// After a run of invalid records, probe one at a time until the first
		// non-invalid response. Resume batching immediately after that probe.
		if leftInvalid && middle >= 4 {
			for i := middle; i < len(batch); i++ {
				if !pipeline.persistEvents(ctx, batch[i:i+1], events[i:i+1:i+1]) {
					if i+1 < len(batch) {
						pipeline.persistEvents(ctx, batch[i+1:], events[i+1:])
					}
					return false
				}
			}
			return true
		}
		rightInvalid := pipeline.persistEvents(ctx, batch[middle:], events[middle:])
		return leftInvalid && rightInvalid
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
	return errors.Is(storeError, telemetry.ErrInvalidEvent)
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

// settle gives back everything an event reserved, then tells its request what became of it.
func (pipeline *Pipeline) settle(queued item, result error) {
	pipeline.releaseShared(queued.bytes)
	queued.releaseProject()
	queued.ack <- result
}
