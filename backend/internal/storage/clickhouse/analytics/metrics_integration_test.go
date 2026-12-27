package analytics_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestMetricPointReadsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	value := 3.5
	point := telemetry.MetricDataPoint{ID: telemetry.DeterministicID(at, "read-point"), ProjectID: chtest.Project, EnvironmentID: chtest.Environment,
		MetricName: "queue.depth", MetricType: telemetry.MetricTypeGauge, ServiceName: "worker", OccurredAt: at, Value: &value,
		Attributes: map[string]any{"queue": "orders", "shard": int64(2)}}
	if err := store.StoreMetrics(ctx, chtest.Project, chtest.Environment, []telemetry.MetricDataPoint{point}); err != nil {
		t.Fatal(err)
	}
	points, err := store.ListMetricPoints(ctx, chtest.Project, analysis.Filter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), To: at.Add(time.Minute), Metric: "queue.depth", Limit: 10})
	if err != nil || len(points) != 1 || points[0].ID != point.ID || *points[0].Value != value || points[0].Attributes["shard"] != "2" {
		t.Fatalf("metric points = %+v, %v", points, err)
	}
	series, err := point.SeriesID()
	if err != nil || points[0].SeriesID != series {
		t.Fatalf("series identity lost in read model: got %q, want %q, error %v", points[0].SeriesID, series, err)
	}
}
