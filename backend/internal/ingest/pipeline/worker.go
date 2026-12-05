package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

const maxPooledEstimateBytes = 64 << 10

type estimateEncoder struct {
	buffer  bytes.Buffer
	encoder *json.Encoder
}

var estimateEncoders = sync.Pool{New: func() any {
	estimator := &estimateEncoder{}
	estimator.encoder = json.NewEncoder(&estimator.buffer)
	return estimator
}}

func (pipeline *Pipeline) worker(ctx context.Context) {
	defer pipeline.waitGroup.Done()
	for {
		first, open := <-pipeline.queue
		if !open {
			return
		}
		pipeline.setQueueDepth(len(pipeline.queue))
		batch := make([]item, 1, pipeline.batchSize)
		batch[0] = first
		timer := time.NewTimer(pipeline.flushInterval)
		queueOpen := true
	collect:
		for len(batch) < pipeline.batchSize {
			select {
			case queued, open := <-pipeline.queue:
				if !open {
					queueOpen = false
					break collect
				}
				batch = append(batch, queued)
				pipeline.setQueueDepth(len(pipeline.queue))
			case <-timer.C:
				break collect
			case <-ctx.Done():
				break collect
			}
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		pipeline.persist(ctx, batch)
		if !queueOpen || ctx.Err() != nil {
			pipeline.rejectRemaining(ctx.Err())
			return
		}
	}
}

// persist stores a batch and acknowledges every item in it. Batches mix events
// from many requests, so when storage rejects event content the batch is split
// until the invalid events are isolated; the rest still commit.
func (pipeline *Pipeline) persist(ctx context.Context, batch []item) {
	groups := make(map[[2]string][]item)
	for _, queued := range batch {
		key := [2]string{queued.event.ProjectID, queued.event.EnvironmentID}
		groups[key] = append(groups[key], queued)
	}
	if len(groups) > 1 {
		jobs := make(chan []item, len(groups))
		for _, group := range groups {
			jobs <- group
		}
		close(jobs)
		var workers sync.WaitGroup
		for range min(2, len(groups)) {
			workers.Go(func() {
				for group := range jobs {
					pipeline.persist(ctx, group)
				}
			})
		}
		workers.Wait()
		return
	}
	storeError := pipeline.storeWithRetry(ctx, batch)
	if errors.Is(storeError, telemetry.ErrInvalidEvent) && len(batch) > 1 {
		middle := len(batch) / 2
		pipeline.persist(ctx, batch[:middle])
		pipeline.persist(ctx, batch[middle:])
		return
	}
	if storeError == nil {
		pipeline.observeCommitted(batch)
	}
	if storeError == nil && pipeline.onPersist != nil && len(batch) > 0 {
		events := make([]telemetry.Event, len(batch))
		for index := range batch {
			events[index] = batch[index].event
		}
		pipeline.onPersist(events)
	}
	for _, queued := range batch {
		pipeline.releaseBytes(queued.bytes)
		if queued.releaseProject != nil {
			queued.releaseProject()
		}
		queued.ack <- storeError
	}
}

// storeWithRetry retries temporary failures only; invalid content fails the
// same way on every attempt.
func (pipeline *Pipeline) storeWithRetry(ctx context.Context, batch []item) (storeError error) {
	events := make([]telemetry.Event, len(batch))
	for index := range batch {
		events[index] = batch[index].event
	}

	startedAt := time.Now()
	defer func() { pipeline.observeBatch(time.Since(startedAt), storeError != nil) }()
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			retryDelay := time.NewTimer(retryBackoff(attempt - 1))
			select {
			case <-retryDelay.C:
			case <-ctx.Done():
				retryDelay.Stop()
				return ctx.Err()
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if attempt > 0 {
			pipeline.observeRetry()
		}
		batchContext, cancelBatch := context.WithTimeout(ctx, pipeline.batchTimeout)
		storeError = pipeline.store(batchContext, events)
		cancelBatch()
		if storeError == nil || errors.Is(storeError, telemetry.ErrInvalidEvent) || ctx.Err() != nil {
			break
		}
	}
	return storeError
}

func retryBackoff(attempt int) time.Duration {
	base := 50 * time.Millisecond
	for range attempt {
		if base >= time.Second {
			base = time.Second
			break
		}
		base *= 2
	}
	jitter := time.Duration(rand.Int64N(int64(base/2) + 1))
	return base/2 + jitter
}

func (pipeline *Pipeline) rejectRemaining(reason error) {
	if reason == nil {
		reason = ErrUnavailable
	}
	for queued := range pipeline.queue {
		pipeline.releaseBytes(queued.bytes)
		if queued.releaseProject != nil {
			queued.releaseProject()
		}
		queued.ack <- reason
	}
}

func (pipeline *Pipeline) releaseBytes(count int64) {
	pipeline.byteBudget.Release(count)
	pipeline.slotBudget.Release(1)
	pipeline.setIngestionBytes(pipeline.inflightBytes.Add(-count))
	pipeline.setIngestionInflight(pipeline.inflightEvents.Add(-1))
}

func (pipeline *Pipeline) setQueueDepth(depth int) {
	if pipeline.metrics != nil {
		pipeline.metrics.SetIngestionQueueDepth(depth)
	}
}

func (pipeline *Pipeline) setIngestionBytes(bytes int64) {
	if pipeline.metrics != nil {
		pipeline.metrics.SetIngestionBytes(bytes)
	}
}

func (pipeline *Pipeline) setIngestionInflight(count int64) {
	if pipeline.metrics != nil {
		pipeline.metrics.SetIngestionInflight(count)
	}
}

// observeCommitted counts records when storage commits them, so records that commit after their
// request was cancelled or failed for another part are still counted.
func (pipeline *Pipeline) observeCommitted(batch []item) {
	if pipeline.metrics == nil {
		return
	}
	var logs, spans int
	for _, queued := range batch {
		switch queued.event.Signal {
		case telemetry.SignalLog:
			logs++
		case telemetry.SignalTrace:
			spans++
		}
	}
	if logs > 0 {
		pipeline.metrics.ObserveIngested("logs", logs)
	}
	if spans > 0 {
		pipeline.metrics.ObserveIngested("traces", spans)
	}
}

func (pipeline *Pipeline) observeAdmissionTimeout() {
	if pipeline.metrics != nil {
		pipeline.metrics.ObserveAdmissionTimeout()
	}
}

func (pipeline *Pipeline) observeRetry() {
	if pipeline.metrics != nil {
		pipeline.metrics.ObserveRetry()
	}
}

func (pipeline *Pipeline) observeBatch(duration time.Duration, failed bool) {
	if pipeline.metrics != nil {
		pipeline.metrics.ObserveBatch(duration, failed)
	}
}

func (pipeline *Pipeline) observeShutdown(outcome string) {
	pipeline.shutdownMetricOnce.Do(func() {
		if pipeline.metrics != nil {
			pipeline.metrics.ObserveIngestionShutdown(outcome)
		}
	})
}

func estimateBytes(value any) int64 {
	if event, ok := value.(telemetry.Event); ok {
		return estimateEventBytes(event)
	}
	estimator := estimateEncoders.Get().(*estimateEncoder)
	estimator.buffer.Reset()
	encodeError := estimator.encoder.Encode(value)
	encodedBytes := estimator.buffer.Len()
	if estimator.buffer.Cap() <= maxPooledEstimateBytes {
		estimateEncoders.Put(estimator)
	}
	if encodeError != nil || encodedBytes == 0 {
		return 1
	}
	return int64(encodedBytes)
}
