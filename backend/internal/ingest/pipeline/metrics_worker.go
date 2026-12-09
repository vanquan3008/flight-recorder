package pipeline

import (
	"context"
	"errors"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func (pipeline *MetricsPipeline) worker(ctx context.Context) {
	for first := range pipeline.queue {
		pipeline.flush(ctx, pipeline.collect(first))
		if ctx.Err() != nil {
			pipeline.rejectRemaining(asUnavailable(ctx, ctx.Err()))
			return
		}
	}
}

// collect merges the requests already waiting, up to a batch of points. It never waits for more.
func (pipeline *MetricsPipeline) collect(first metricBatch) []metricBatch {
	batches := []metricBatch{first}
	for points := len(first.points); points < pipeline.batchSize; {
		select {
		case more, open := <-pipeline.queue:
			if !open {
				return batches
			}
			batches = append(batches, more)
			points += len(more.points)
		default:
			return batches
		}
	}
	return batches
}

// flush stores each project and environment apart. A request only ever holds points of one.
func (pipeline *MetricsPipeline) flush(ctx context.Context, batches []metricBatch) {
	scopes := make(map[[2]string][]metricBatch)
	for _, batch := range batches {
		key := [2]string{batch.points[0].ProjectID, batch.points[0].EnvironmentID}
		scopes[key] = append(scopes[key], batch)
	}
	for _, scope := range scopes {
		pipeline.flushScope(ctx, scope)
	}
}

// flushScope writes the requests together. Only when storage rejects some of their content is each
// written apart, to find whose it is.
func (pipeline *MetricsPipeline) flushScope(ctx context.Context, batches []metricBatch) {
	if len(batches) > 1 {
		var points []telemetry.MetricDataPoint
		for _, batch := range batches {
			points = append(points, batch.points...)
		}
		writeError := pipeline.write(ctx, points)
		if !errors.Is(writeError, telemetry.ErrInvalidEvent) {
			for _, batch := range batches {
				pipeline.settle(batch, metricResult{err: writeError})
			}
			return
		}
	}
	for _, batch := range batches {
		pipeline.settle(batch, pipeline.storePoints(ctx, batch.points))
	}
}

// storePoints splits points that storage rejects until the invalid ones are isolated; the rest still
// commit. A temporary failure ends it, because the sender retries all of them.
func (pipeline *MetricsPipeline) storePoints(ctx context.Context, points []telemetry.MetricDataPoint) metricResult {
	writeError := pipeline.write(ctx, points)
	if !errors.Is(writeError, telemetry.ErrInvalidEvent) {
		return metricResult{err: writeError}
	}
	if len(points) == 1 {
		return metricResult{rejected: 1}
	}
	middle := len(points) / 2
	first := pipeline.storePoints(ctx, points[:middle])
	if first.err != nil {
		return first
	}
	second := pipeline.storePoints(ctx, points[middle:])
	return metricResult{rejected: first.rejected + second.rejected, err: second.err}
}

// write stores points and counts them as they commit, even if their request fails elsewhere.
func (pipeline *MetricsPipeline) write(ctx context.Context, points []telemetry.MetricDataPoint) error {
	storeContext, cancel := context.WithTimeout(ctx, pipeline.batchTimeout)
	defer cancel()
	if storeError := pipeline.store(storeContext, points); storeError != nil {
		return asUnavailable(ctx, storeError)
	}
	pipeline.metrics.ObserveIngested("metrics", len(points))
	return nil
}

// settle gives back everything a request reserved, then tells it what became of its points.
func (pipeline *MetricsPipeline) settle(batch metricBatch, result metricResult) {
	pipeline.release(batch)
	batch.ack <- result
}

func (pipeline *MetricsPipeline) release(batch metricBatch) {
	pipeline.queued.Add(-int64(len(batch.points)))
	pipeline.byteBudget.Release(batch.bytes)
	batch.releaseProject()
}

func (pipeline *MetricsPipeline) rejectRemaining(reason error) {
	for batch := range pipeline.queue {
		pipeline.release(batch)
		batch.ack <- metricResult{err: reason}
	}
}
