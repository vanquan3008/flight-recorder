package pipeline

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func TestMetricsBatchSizeLimitsSplitAndMergedWrites(t *testing.T) {
	var writes []int
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 8, BatchSize: 3, Workers: 1},
		func(_ context.Context, points []telemetry.MetricDataPoint) error {
			writes = append(writes, len(points))
			return nil
		})
	pipe.Start()
	n, rejected, err := pipe.SubmitMetrics(context.Background(), make([]telemetry.MetricDataPoint, 7))
	if err != nil || n != 7 || rejected != 0 {
		t.Errorf("submit = %d, %d, %v", n, rejected, err)
	}
	if err := pipe.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(writes, []int{3, 3, 1}) {
		t.Errorf("split writes=%v", writes)
	}

	writes = nil
	var batches []metricBatch
	for _, size := range []int{1, 1, 2} {
		batches = append(batches, metricBatch{points: make([]telemetry.MetricDataPoint, size), ack: make(chan metricResult, 1), releaseProject: func() {}})
	}
	pipe.queued.Store(4)
	pipe.flush(context.Background(), batches)
	for _, batch := range batches {
		if result := <-batch.ack; result.err != nil || result.rejected != 0 {
			t.Error(result)
		}
	}
	if !slices.Equal(writes, []int{2, 2}) || pipe.queued.Load() != 0 {
		t.Fatalf("merged writes=%v, queued=%d", writes, pipe.queued.Load())
	}
}

func TestMetricWorkersKeepCapacityForAnotherProject(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started := make(chan string, 3)
	release := make(chan struct{})
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 1, Workers: 2}, func(ctx context.Context, points []telemetry.MetricDataPoint) error {
		started <- points[0].ProjectID
		if points[0].ProjectID == "busy" {
			select {
			case <-release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	})
	pipe.Start()
	defer func() {
		close(release)
		if err := pipe.Shutdown(ctx); err != nil || pipe.queued.Load() != 0 {
			t.Errorf("drain: %v, remaining %d", err, pipe.queued.Load())
		}
	}()
	for _, id := range []string{"busy", "busy", "other"} {
		batches, _ := pipe.split([]telemetry.MetricDataPoint{{ProjectID: id}})
		if err := pipe.admit(batches[0]); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		select {
		case id := <-started:
			if id == "other" {
				return
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	t.Fatal("busy project occupied both workers")
}
