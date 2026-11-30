package metrics

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry/telemetrytest"
)

func gauge() telemetry.MetricDataPoint {
	at := time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC)
	return telemetry.MetricDataPoint{ID: telemetry.DeterministicID(at, "gauge"), ProjectID: telemetrytest.Project, EnvironmentID: telemetrytest.Environment,
		MetricName: "queue.depth", MetricType: telemetry.MetricTypeGauge, ServiceName: "api", OccurredAt: at}
}

func TestMetricPointStoresNonFiniteValuesAsNullAndKeepsTheSeriesID(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		point := gauge()
		point.Value, point.HistSum, point.HistMin, point.HistMax = &value, &value, &value, &value
		row, err := metricPoint(point)
		if err != nil {
			t.Fatal(err)
		}
		if row.Value != nil || row.HistSum != nil || row.HistMin != nil || row.HistMax != nil {
			t.Errorf("%v was stored: %+v", value, row)
		}
		if row.SeriesID != point.SeriesID() || row.StartedAt != nil || row.HistBuckets != "" || row.Attributes == nil {
			t.Errorf("gauge row: %+v", row)
		}
	}
}

func TestMetricPointKeepsTheOpenHistogramBound(t *testing.T) {
	point := gauge()
	point.MetricType, point.StartedAt = telemetry.MetricTypeHistogram, point.OccurredAt.Add(-time.Minute)
	point.HistBuckets = []telemetry.HistogramBucket{{UpperBound: 1, Count: 2}, {UpperBound: math.Inf(1), Count: 1}}
	row, err := metricPoint(point)
	if err != nil || row.HistBuckets != `[{"bound":1,"count":2},{"bound":null,"count":1}]` || row.StartedAt == nil {
		t.Fatalf("histogram row: %+v, %v", row, err)
	}
}

// The store has no client, so a batch that got as far as writing would panic.
func TestStoreMetricsRejectsABadBatchBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*telemetry.MetricDataPoint){
		"another project":  func(point *telemetry.MetricDataPoint) { point.ProjectID = "01900000-0000-7000-8000-000000000099" },
		"unsupported type": func(point *telemetry.MetricDataPoint) { point.MetricType = "summary" },
		"no timestamp":     func(point *telemetry.MetricDataPoint) { point.OccurredAt = time.Time{} },
	} {
		bad := gauge()
		change(&bad)
		err := New(nil).StoreMetrics(context.Background(), telemetrytest.Project, telemetrytest.Environment, []telemetry.MetricDataPoint{gauge(), bad})
		if !errors.Is(err, telemetry.ErrInvalidEvent) {
			t.Errorf("%s: want a permanent content failure, got %v", name, err)
		}
	}
}
