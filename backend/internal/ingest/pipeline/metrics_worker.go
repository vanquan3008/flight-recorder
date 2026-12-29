package pipeline

import (
	"context"
	"errors"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func (pipeline *MetricsPipeline) worker(ctx context.Context) {
	for {
		project, batches := pipeline.queue.take(pipeline.batchSize)
		if project == nil {
			return
		}
		if err := ctx.Err(); err != nil {
			for _, batch := range batches {
				pipeline.release(batch)
				batch.ack <- metricResult{err: asUnavailable(ctx, err)}
			}
		} else {
			pipeline.flush(ctx, batches)
		}
		clear(batches)
		pipeline.queue.finish(project)
	}
}

// flush stores each project and environment apart. A request only ever holds points of one.
func (pipeline *MetricsPipeline) flush(ctx context.Context, batches []metricBatch) {
	if len(batches) == 1 {
		pipeline.flushScope(ctx, batches)
		return
	}
	scopes := make(map[[2]string][]metricBatch)
	for _, batch := range batches {
		key := [2]string{batch.points[0].ProjectID, batch.points[0].EnvironmentID}
		scopes[key] = append(scopes[key], batch)
	}
	for _, scope := range scopes {
		start, count := 0, 0
		for i, batch := range scope {
			if count+len(batch.points) > pipeline.batchSize {
				pipeline.flushScope(ctx, scope[start:i])
				start, count = i, 0
			}
			count += len(batch.points)
		}
		pipeline.flushScope(ctx, scope[start:])
	}
}

// flushScope writes the requests together. Only when storage rejects some of their content is each
// written apart, to find whose it is.
func (pipeline *MetricsPipeline) flushScope(ctx context.Context, batches []metricBatch) {
	if len(batches) > 1 {
		count := 0
		for _, batch := range batches {
			count += len(batch.points)
		}
		points := make([]telemetry.MetricDataPoint, 0, count)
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

// write stores points with bounded retry for transient failures and counts them as they commit,
// even if their request fails elsewhere.
func (pipeline *MetricsPipeline) write(ctx context.Context, points []telemetry.MetricDataPoint) (writeError error) {
	startedAt := time.Now()
	defer func() { pipeline.metrics.ObserveMetricsBatch(time.Since(startedAt), writeError != nil) }()
	attempts := pipeline.maxRetries + 1
	for attempt := range attempts {
		if attempt > 0 {
			retryDelay := time.NewTimer(retryBackoff(attempt - 1))
			select {
			case <-retryDelay.C:
			case <-ctx.Done():
				retryDelay.Stop()
				return asUnavailable(ctx, ctx.Err())
			}
			pipeline.metrics.ObserveMetricsRetry()
		}
		if err := ctx.Err(); err != nil {
			return asUnavailable(ctx, err)
		}
		storeContext, cancel := context.WithTimeout(ctx, pipeline.batchTimeout)
		writeError = pipeline.store(storeContext, points)
		cancel()
		if writeError == nil {
			pipeline.metrics.ObserveIngested("metrics", len(points))
			return nil
		}
		if errors.Is(writeError, telemetry.ErrInvalidEvent) || ctx.Err() != nil {
			return asUnavailable(ctx, writeError)
		}
	}
	return asUnavailable(ctx, writeError)
}

// settle gives back everything a request reserved, then tells it what became of its points.
func (pipeline *MetricsPipeline) settle(batch metricBatch, result metricResult) {
	pipeline.release(batch)
	batch.ack <- result
}

func (pipeline *MetricsPipeline) release(batch metricBatch) {
	pipeline.releasePoints(int64(len(batch.points)))
	pipeline.byteBudget.Release(batch.bytes)
	batch.releaseProject()
}
