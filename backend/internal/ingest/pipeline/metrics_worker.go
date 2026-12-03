package pipeline

import (
	"context"
	"errors"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func (p *MetricsPipeline) worker(ctx context.Context) {
	defer p.waitGroup.Done()
	for {
		select {
		case <-ctx.Done():
			p.rejectRemaining(ctx.Err())
			return
		case first, open := <-p.queue:
			if !open {
				return
			}
			batches := []metricBatch{first}
			points := len(first.points)

		collect:
			for points < p.batchSize {
				select {
				case <-ctx.Done():
					p.flush(ctx, batches)
					p.rejectRemaining(ctx.Err())
					return
				case more, open := <-p.queue:
					if !open {
						break collect
					}
					batches = append(batches, more)
					points += len(more.points)
				default:
					break collect
				}
			}
			p.flush(ctx, batches)
		}
	}
}

func (p *MetricsPipeline) flush(ctx context.Context, batches []metricBatch) {
	groups := make(map[[2]string][]metricBatch)
	for _, batch := range batches {
		if len(batch.points) == 0 {
			continue
		}
		point := batch.points[0]
		key := [2]string{point.ProjectID, point.EnvironmentID}
		groups[key] = append(groups[key], batch)
	}
	if len(groups) > 1 {
		for _, group := range groups {
			p.flush(ctx, group)
		}
		return
	}
	totalPoints := 0
	for _, batch := range batches {
		totalPoints += len(batch.points)
	}

	points := make([]telemetry.MetricDataPoint, 0, totalPoints)
	for _, batch := range batches {
		points = append(points, batch.points...)
	}

	storeCtx, cancel := context.WithTimeout(ctx, p.batchTimeout)
	defer cancel()

	writeError := p.store(storeCtx, points)

	if errors.Is(writeError, telemetry.ErrInvalidEvent) && len(batches) > 1 {
		for _, batch := range batches {
			p.flush(ctx, []metricBatch{batch})
		}
		return
	}

	if writeError != nil && !errors.Is(writeError, telemetry.ErrInvalidEvent) && p.metrics != nil {
		p.metrics.ObserveRejected("metrics", "storage", len(points))
	}

	for _, batch := range batches {
		p.releaseBatch(batch, writeError)
	}
}

func (p *MetricsPipeline) releaseBatch(batch metricBatch, result error) {
	p.queued.Add(-int64(len(batch.points)))
	p.byteBudget.Release(batch.bytes)
	if batch.releaseProject != nil {
		batch.releaseProject()
	}
	select {
	case batch.ack <- result:
	default:
	}
}

func (p *MetricsPipeline) rejectRemaining(reason error) {
	if reason == nil {
		reason = ErrUnavailable
	}
	for {
		select {
		case batch, open := <-p.queue:
			if !open {
				return
			}
			p.releaseBatch(batch, reason)
		default:
			return
		}
	}
}
