package pipeline

import (
	"context"
	"errors"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func TestInvalidMetricRequestDoesNotFailRequestsMergedWithIt(t *testing.T) {
	var writes [][]string
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 8}, func(_ context.Context, points []telemetry.MetricDataPoint) error {
		names := make([]string, len(points))
		for index, point := range points {
			names[index] = point.MetricName
			if point.MetricName == "bad" {
				return telemetry.ErrInvalidEvent
			}
		}
		writes = append(writes, names)
		return nil
	})
	names := []string{"first", "bad", "last"}
	batches := make([]metricBatch, len(names))
	for index, name := range names {
		batches[index] = metricBatch{points: []telemetry.MetricDataPoint{{MetricName: name}}, ack: make(chan metricResult, 1), releaseProject: func() {}}
	}
	pipe.queued.Store(int64(len(names)))
	pipe.flush(context.Background(), batches)
	for index, wantInvalid := range []bool{false, true, false} {
		result := <-batches[index].ack
		if invalid := result.rejected == 1; result.err != nil || invalid != wantInvalid {
			t.Fatalf("request %q = %+v, want invalid %t", names[index], result, wantInvalid)
		}
	}
	if len(writes) != 2 || pipe.queued.Load() != 0 {
		t.Fatalf("writes = %v, queued = %d; valid requests must still commit", writes, pipe.queued.Load())
	}
}

func TestInvalidMetricPointIsIsolatedFromItsRequest(t *testing.T) {
	stored := 0
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 64, Workers: 1}, func(_ context.Context, points []telemetry.MetricDataPoint) error {
		for _, point := range points {
			if point.MetricName == "bad" {
				return telemetry.ErrInvalidEvent
			}
		}
		stored += len(points)
		return nil
	})
	pipe.Start()
	points := make([]telemetry.MetricDataPoint, 100)
	points[0].MetricName, points[57].MetricName = "bad", "bad"
	persisted, rejected, err := pipe.SubmitMetrics(context.Background(), points)
	if err != nil || persisted != 98 || rejected != 2 {
		t.Fatalf("persisted=%d rejected=%d error=%v, want 98, 2 and no retryable error", persisted, rejected, err)
	}
	if err := pipe.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if stored != 98 {
		t.Fatalf("stored %d points, want the 98 valid ones", stored)
	}
}

func TestMetricsOutageDuringIsolationIsRetryable(t *testing.T) {
	calls := 0
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 64, Workers: 1}, func(context.Context, []telemetry.MetricDataPoint) error {
		if calls++; calls == 1 {
			return telemetry.ErrInvalidEvent
		}
		return errors.New("database unavailable")
	})
	pipe.Start()
	defer func() { _ = pipe.Shutdown(context.Background()) }()
	if persisted, rejected, err := pipe.SubmitMetrics(context.Background(), make([]telemetry.MetricDataPoint, 4)); err == nil || persisted != 0 || rejected != 0 {
		t.Fatalf("persisted=%d rejected=%d error=%v; the client must be told to retry", persisted, rejected, err)
	}
}
