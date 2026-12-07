package pipeline

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func TestMetricsPipelineSubmitAndShutdownAreSafeConcurrently(t *testing.T) {
	pipeline := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 1, BatchSize: 1, Workers: 1}, func(context.Context, []telemetry.MetricDataPoint) error {
		return nil
	})
	pipeline.Start()

	var submitters sync.WaitGroup
	point := telemetry.MetricDataPoint{MetricName: "requests"}
	for range 32 {
		submitters.Add(1)
		go func() {
			defer submitters.Done()
			for range 32 {
				_, _, _ = pipeline.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{point})
			}
		}()
	}

	shutdownDone := make(chan error, 1)
	go func() {
		shutdownDone <- pipeline.Shutdown(context.Background())
	}()
	submitters.Wait()
	select {
	case err := <-shutdownDone:
		if err != nil {
			t.Fatalf("shutdown failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("metrics pipeline shutdown did not complete")
	}
}

func TestMetricsByteBudgetIncludesActiveWritesAndIsReleased(t *testing.T) {
	for _, test := range []struct {
		name string
		err  error
	}{{"success", nil}, {"failure", errors.New("database unavailable")}} {
		t.Run(test.name, func(t *testing.T) {
			point := telemetry.MetricDataPoint{MetricName: "requests", Attributes: map[string]any{"label": strings.Repeat("x", 4096)}}
			budget := estimateMetricBytes(point)
			started, release := make(chan struct{}), make(chan struct{})
			pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 1, Workers: 1, QueueMaxBytes: budget}, func(ctx context.Context, _ []telemetry.MetricDataPoint) error {
				started <- struct{}{}
				select {
				case <-release:
					return test.err
				case <-ctx.Done():
					return ctx.Err()
				}
			})
			pipe.Start()
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), time.Second)
				defer cancel()
				if err := pipe.Shutdown(ctx); err != nil {
					t.Errorf("shutdown: %v", err)
				}
			})
			first := make(chan error, 1)
			go func() {
				_, _, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{point})
				first <- err
			}()
			select {
			case <-started:
			case <-time.After(time.Second):
				t.Fatal("store did not start")
			}
			if persisted, _, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{point}); persisted != 0 || err == nil {
				t.Fatalf("active write did not hold byte budget: persisted=%d error=%v", persisted, err)
			}
			close(release)
			if err := <-first; (err == nil) != (test.err == nil) {
				t.Fatalf("first request error = %v, want %v", err, test.err)
			}
			if pipe.queued.Load() != 0 || !pipe.byteBudget.TryAcquire(budget) {
				t.Fatal("completed write leaked its point or byte budget")
			}
			pipe.byteBudget.Release(budget)
			if pipe.DroppedTotal() != 1 {
				t.Fatalf("dropped = %d, want 1", pipe.DroppedTotal())
			}
		})
	}
}

func TestMetricsSubmitAcknowledgesOnlyAfterStoreCommits(t *testing.T) {
	storeStarted, releaseStore := make(chan struct{}), make(chan struct{})
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 1, Workers: 1}, func(context.Context, []telemetry.MetricDataPoint) error {
		close(storeStarted)
		<-releaseStore
		return nil
	})
	pipe.Start()
	result := make(chan [3]any, 1)
	go func() {
		persisted, rejected, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{{MetricName: "requests"}})
		result <- [3]any{persisted, rejected, err}
	}()
	<-storeStarted
	select {
	case <-result:
		t.Fatal("SubmitMetrics returned before the store committed")
	case <-time.After(50 * time.Millisecond):
	}
	close(releaseStore)
	if got := <-result; got[0] != 1 || got[1] != 0 || got[2] != nil {
		t.Fatalf("result = %v, want 1 persisted", got)
	}
	shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := pipe.Shutdown(shutdown); err != nil {
		t.Fatal(err)
	}
}

func TestMetricsStorageFailureIsRetryableNotAcknowledged(t *testing.T) {
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 1, Workers: 1}, func(context.Context, []telemetry.MetricDataPoint) error {
		return errors.New("database unavailable")
	})
	pipe.Start()
	persisted, rejected, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{{MetricName: "requests"}})
	if persisted != 0 || rejected != 0 || err == nil {
		t.Fatalf("storage outage: persisted=%d rejected=%d error=%v; the client must be told to retry", persisted, rejected, err)
	}
	shutdown, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = pipe.Shutdown(shutdown)
}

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

func TestMetricsRequestLargerThanTheBudgetIsStoredInParts(t *testing.T) {
	point := telemetry.MetricDataPoint{ProjectID: "project", MetricName: "requests"}
	huge := point
	huge.Attributes = map[string]any{"label": strings.Repeat("x", 64<<10)}
	var writes []int
	pipe := NewMetricsPipeline(MetricsPipelineConfig{
		QueueSize: 4, BatchSize: 64, Workers: 1,
		QueueMaxBytes: 2 * 3 * estimateMetricBytes(point), // A project may hold half: three points.
	}, func(_ context.Context, points []telemetry.MetricDataPoint) error {
		writes = append(writes, len(points))
		return nil
	})
	pipe.Start()
	persisted, rejected, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{point, point, point, point, huge, point, point, point, point})
	if err != nil || persisted != 8 || rejected != 1 {
		t.Fatalf("persisted=%d rejected=%d error=%v, want 8, 1 and no retryable error", persisted, rejected, err)
	}
	if err := pipe.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(writes, []int{3, 1, 3, 1}) || pipe.queued.Load() != 0 {
		t.Fatalf("writes = %v, still queued = %d", writes, pipe.queued.Load())
	}
}

func TestMetricsShutdownTimeoutFailsInFlightRequestsRetryably(t *testing.T) {
	storeStarted := make(chan struct{})
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 1, Workers: 1}, func(ctx context.Context, _ []telemetry.MetricDataPoint) error {
		close(storeStarted)
		<-ctx.Done()
		return ctx.Err()
	})
	pipe.Start()
	submitError := make(chan error, 1)
	go func() {
		_, _, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{{MetricName: "requests"}})
		submitError <- err
	}()
	<-storeStarted
	shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := pipe.Shutdown(shutdown); err == nil {
		t.Fatal("shutdown reported success while a write was still running")
	}
	select {
	case err := <-submitError:
		if err == nil {
			t.Fatal("an unfinished write was acknowledged")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight request was never answered after shutdown")
	}
}

func TestMetricByteEstimateIncludesHistogramAndMetadata(t *testing.T) {
	point := telemetry.MetricDataPoint{Attributes: map[string]any{"label": strings.Repeat("x", 4096)}}
	withoutBuckets := estimateMetricBytes(point)
	point.HistBuckets = []telemetry.HistogramBucket{{UpperBound: math.Inf(1), Count: 1}}
	if size := estimateMetricBytes(point); size <= 4096 || size != withoutBuckets+16 {
		t.Fatalf("histogram estimate = %d, metadata estimate = %d", size, withoutBuckets)
	}
}

func TestMetricsPipelineReadyOnlyWhileAcceptingRequests(t *testing.T) {
	pipeline := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 1, BatchSize: 1, Workers: 1}, func(context.Context, []telemetry.MetricDataPoint) error { return nil })
	if pipeline.Ready() {
		t.Fatal("ready before Start")
	}
	pipeline.Start()
	if !pipeline.Ready() {
		t.Fatal("not ready after Start")
	}
	if err := pipeline.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if pipeline.Ready() {
		t.Fatal("still ready after Shutdown")
	}
}

func TestMetricsRequestThatCanNeverFitIsRejectedNotRetried(t *testing.T) {
	stored := false
	pipeline := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 4, BatchSize: 4, Workers: 1, QueueMaxBytes: 1024}, func(context.Context, []telemetry.MetricDataPoint) error {
		stored = true
		return nil
	})
	pipeline.Start()
	defer func() { _ = pipeline.Shutdown(context.Background()) }()

	persisted, rejected, err := pipeline.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{{MetricName: "requests"}})
	if err != nil || persisted != 0 || rejected != 1 || stored {
		t.Fatalf("persisted=%d rejected=%d err=%v stored=%t; a request over the byte budget cannot succeed on retry", persisted, rejected, err, stored)
	}
	if pipeline.DroppedTotal() != 0 {
		t.Fatalf("a rejected request must not count as dropped by backpressure: %d", pipeline.DroppedTotal())
	}
}
