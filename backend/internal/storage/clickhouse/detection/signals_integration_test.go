package detection_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

var detectionScope = config.IngestionConfig{ProjectID: chtest.Project, EnvironmentID: chtest.Environment}

func TestServiceAndDependencyDetectionIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	var spans []telemetry.Event
	for index := range 40 { // a steady, healthy baseline
		at := end.Add(-30*time.Minute + time.Duration(index)*30*time.Second)
		spans = append(spans, chtest.ServerSpan(at, fmt.Sprint("baseline", index), "api", 10*time.Millisecond, "OK"))
		call := chtest.Span(at, fmt.Sprint("db-baseline", index))
		call.ServiceName, call.Duration, call.Status = "api", 10*time.Millisecond, "OK"
		spans = append(spans, call)
	}
	for index := range 20 { // the current window fails and its database calls slow down
		at := end.Add(-4*time.Minute + time.Duration(index)*10*time.Second)
		spans = append(spans, chtest.ServerSpan(at, fmt.Sprint("current", index), "api", 10*time.Millisecond, "ERROR"))
		call := chtest.Span(at, fmt.Sprint("db-current", index))
		call.ServiceName, call.Duration, call.Status = "api", 200*time.Millisecond, "OK"
		spans = append(spans, call)
	}
	if err := store.StoreSpans(ctx, chtest.Project, chtest.Environment, spans); err != nil {
		t.Fatal(err)
	}
	services, err := store.DetectServiceEvidence(ctx, detectionScope, end)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, item := range services {
		found[item.Item.MetricName] = item.Service == "api" && len(item.Item.TraceIDs) > 0 && len(item.Item.TraceIDs) <= 5
	}
	if !found["error_rate"] {
		t.Fatalf("error rate rise not detected: %+v", services)
	}
	dependencies, err := store.DetectDependencyEvidence(ctx, detectionScope, end)
	if err != nil || len(dependencies) != 1 || dependencies[0].Item.EntityID != "database:orders" || dependencies[0].Item.MetricName != "latency" {
		t.Fatalf("dependency evidence = %+v, %v", dependencies, err)
	}
}

func TestMetricDetectionSeparatesDimensionsAndUsesCounterRatesIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	var points []telemetry.MetricDataPoint
	for _, region := range []string{"one", "two"} {
		for index, age := range []time.Duration{30 * time.Minute, 20 * time.Minute, 4 * time.Minute, 2 * time.Minute} {
			value := map[string][]float64{"one": {1, 1, 3, 3}, "two": {10, 10, 1, 1}}[region][index]
			point := chtest.MetricPoint(end.Add(-age), "queue.backlog", value, region)
			point.Attributes = map[string]any{"region": region, "queue.name": "orders"}
			points = append(points, point)
		}
	}
	monotonic := true
	for index, age := range []time.Duration{33 * time.Minute, 23 * time.Minute, 13 * time.Minute, 4 * time.Minute, 3 * time.Minute, 2 * time.Minute} {
		point := chtest.MetricPoint(end.Add(-age), "queue.processed", []float64{100, 200, 300, 305, 306, 307}[index])
		point.MetricType, point.Temporality, point.IsMonotonic, point.StartedAt = telemetry.MetricTypeSum, "cumulative", &monotonic, end.Add(-time.Hour)
		points = append(points, point)
	}
	if err := store.StoreMetrics(ctx, chtest.Project, chtest.Environment, points); err != nil {
		t.Fatal(err)
	}
	evidence, err := store.DetectMetricEvidence(ctx, detectionScope, end)
	if err != nil || len(evidence) != 2 {
		t.Fatalf("evidence = %+v, %v", evidence, err)
	}
	foundBacklog, foundRate := false, false
	for _, item := range evidence {
		if item.Item.SeriesID == "" {
			t.Fatal("series identity missing")
		}
		switch item.Item.MetricName {
		case "queue.backlog":
			foundBacklog = item.Item.Direction == "increase" && item.Item.ObservedValue == 3 && item.Item.BaselineValue == 1 && item.Item.EntityID == "queue:orders"
		case "queue.processed":
			foundRate = item.Item.Direction == "decrease" && item.Item.ObservedValue < item.Item.BaselineValue*.5
		}
	}
	if !foundBacklog || !foundRate {
		t.Fatalf("incorrect dimension or rate evidence: %+v", evidence)
	}
}

func TestHistogramAndCounterResetDetectionIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	var points []telemetry.MetricDataPoint
	for index, age := range []time.Duration{30 * time.Minute, 25 * time.Minute, 20 * time.Minute, 4 * time.Minute, 2 * time.Minute} {
		point := chtest.MetricPoint(end.Add(-age), "request.duration", 0)
		point.Value, point.MetricType, point.MetricUnit, point.Temporality = nil, telemetry.MetricTypeHistogram, "ms", "delta"
		point.StartedAt = point.OccurredAt.Add(-time.Minute)
		count, sum := []int64{100, 10000, 1, 100, 1}[index], []float64{1000, 0, 100, 1000, 200}[index]
		point.HistCount, point.HistSum = &count, &sum
		if index == 1 { // a histogram without a sum adds neither mean nor denominator
			point.HistSum = nil
		}
		points = append(points, point)
	}
	monotonic := true
	for index, age := range []time.Duration{33 * time.Minute, 23 * time.Minute, 13 * time.Minute, 4 * time.Minute, 2 * time.Minute} {
		point := chtest.MetricPoint(end.Add(-age), "queue.processed", []float64{100, 200, 300, 1, 2}[index])
		point.MetricType, point.Temporality, point.IsMonotonic, point.StartedAt = telemetry.MetricTypeSum, "cumulative", &monotonic, end.Add(-time.Hour)
		if index >= 3 {
			point.StartedAt = end.Add(-5 * time.Minute)
		}
		points = append(points, point)
	}
	if err := store.StoreMetrics(ctx, chtest.Project, chtest.Environment, points); err != nil {
		t.Fatal(err)
	}
	evidence, err := store.DetectMetricEvidence(ctx, detectionScope, end)
	if err != nil || len(evidence) != 1 || evidence[0].Item.MetricName != "queue.processed" || evidence[0].Item.Direction != "decrease" {
		t.Fatalf("histogram means must not alarm and a reset must read its new interval: %+v, %v", evidence, err)
	}
}
