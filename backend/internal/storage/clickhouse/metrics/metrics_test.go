package metrics

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

const (
	testProjectID     = "01900000-0000-7000-8000-000000000001"
	testEnvironmentID = "01900000-0000-7000-8000-000000000002"
)

func gauge() telemetry.MetricDataPoint {
	at := time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC)
	value := 1.0
	return telemetry.MetricDataPoint{ID: telemetry.DeterministicID(at, "gauge"), ProjectID: testProjectID, EnvironmentID: testEnvironmentID,
		MetricName: "queue.depth", MetricType: telemetry.MetricTypeGauge, ServiceName: "api", OccurredAt: at, Value: &value}
}

func TestMetricPointRejectsNonFiniteValues(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		point := gauge()
		point.Value = &value
		if _, err := metricPoint(point); !errors.Is(err, telemetry.ErrInvalidEvent) {
			t.Fatalf("value %v: want permanent content error, got %v", value, err)
		}
	}
}

func TestMetricPointKeepsTheSeriesID(t *testing.T) {
	point := gauge()
	row, err := metricPoint(point)
	if err != nil {
		t.Fatal(err)
	}
	seriesID, err := point.SeriesID()
	if err != nil || row.SeriesID != seriesID || row.StartedAt != nil || row.HistBuckets != "" || row.Attributes == nil {
		t.Fatalf("gauge row: %+v, %v", row, err)
	}
}

func TestMetricPointKeepsTheOpenHistogramBound(t *testing.T) {
	point := gauge()
	point.MetricType, point.StartedAt = telemetry.MetricTypeHistogram, point.OccurredAt.Add(-time.Minute)
	count := int64(3)
	point.Value, point.HistCount, point.Temporality = nil, &count, "cumulative"
	point.HistBuckets = []telemetry.HistogramBucket{{UpperBound: 1, Count: 2}, {UpperBound: math.Inf(1), Count: 1}}
	row, err := metricPoint(point)
	if err != nil || row.HistBuckets != `[{"bound":1,"count":2},{"bound":null,"count":1}]` || row.StartedAt == nil {
		t.Fatalf("histogram row: %+v, %v", row, err)
	}
}

// The store has no client, so a batch that got as far as writing would panic.
func TestStoreMetricsRejectsABadBatchBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*telemetry.MetricDataPoint){
		"another project":        func(point *telemetry.MetricDataPoint) { point.ProjectID = "01900000-0000-7000-8000-000000000099" },
		"unsupported type":       func(point *telemetry.MetricDataPoint) { point.MetricType = "summary" },
		"missing value":          func(point *telemetry.MetricDataPoint) { point.Value = nil },
		"unencodable attributes": func(point *telemetry.MetricDataPoint) { point.Attributes = map[string]any{"bad": make(chan int)} },
		"no timestamp":           func(point *telemetry.MetricDataPoint) { point.OccurredAt = time.Time{} },
	} {
		bad := gauge()
		change(&bad)
		err := New(nil).StoreMetrics(context.Background(), testProjectID, testEnvironmentID, []telemetry.MetricDataPoint{gauge(), bad})
		if !errors.Is(err, telemetry.ErrInvalidEvent) {
			t.Errorf("%s: want a permanent content failure, got %v", name, err)
		}
	}
}
