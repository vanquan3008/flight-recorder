package telemetry

import (
	"errors"
	"math"
	"testing"
	"time"
)

func metricGauge() MetricDataPoint {
	event := validEvent()
	value := 1.0
	return MetricDataPoint{ID: event.ID, ProjectID: event.ProjectID, EnvironmentID: event.EnvironmentID,
		ServiceName: "api", MetricName: "requests", MetricType: MetricTypeGauge, OccurredAt: event.Timestamp, Value: &value}
}

func metricHistogram() MetricDataPoint {
	point := metricGauge()
	count := int64(3)
	point.MetricType, point.Value, point.Temporality, point.HistCount = MetricTypeHistogram, nil, "cumulative", &count
	point.HistBuckets = []HistogramBucket{{UpperBound: 1, Count: 2}, {UpperBound: math.Inf(1), Count: 1}}
	return point
}

func TestMetricValidateRejectsInvalidRecordedPoints(t *testing.T) {
	for name, change := range map[string]func(*MetricDataPoint){
		"bad ID":             func(p *MetricDataPoint) { p.ID = "invalid" },
		"missing project":    func(p *MetricDataPoint) { p.ProjectID = "" },
		"missing scope":      func(p *MetricDataPoint) { p.EnvironmentID = "" },
		"blank name":         func(p *MetricDataPoint) { p.MetricName = " " },
		"blank service":      func(p *MetricDataPoint) { p.ServiceName = " " },
		"timestamp":          func(p *MetricDataPoint) { p.OccurredAt = time.Time{} },
		"start after end":    func(p *MetricDataPoint) { p.StartedAt = p.OccurredAt.Add(time.Second) },
		"no recorded data":   func(p *MetricDataPoint) { p.Flags = 1 },
		"unknown type":       func(p *MetricDataPoint) { p.MetricType = "other" },
		"missing value":      func(p *MetricDataPoint) { p.Value = nil },
		"infinite value":     func(p *MetricDataPoint) { v := math.Inf(1); p.Value = &v },
		"NaN value":          func(p *MetricDataPoint) { v := math.NaN(); p.Value = &v },
		"gauge temporality":  func(p *MetricDataPoint) { p.Temporality = "delta" },
		"gauge monotonicity": func(p *MetricDataPoint) { v := false; p.IsMonotonic = &v },
		"sum monotonicity":   func(p *MetricDataPoint) { p.MetricType, p.Temporality = MetricTypeSum, "delta" },
		"negative monotonic sum": func(p *MetricDataPoint) {
			v, monotonic := -1.0, true
			p.MetricType, p.Temporality, p.IsMonotonic, p.Value = MetricTypeSum, "delta", &monotonic, &v
		},
		"invalid sum temporality": func(p *MetricDataPoint) {
			monotonic := false
			p.MetricType, p.Temporality, p.IsMonotonic = MetricTypeSum, "other", &monotonic
		},
		"mixed payload": func(p *MetricDataPoint) { count := int64(0); p.HistCount = &count },
		"bad exemplar":  func(p *MetricDataPoint) { p.Exemplars = []MetricExemplar{{Value: 1}} },
	} {
		t.Run(name, func(t *testing.T) {
			point := metricGauge()
			change(&point)
			if err := point.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf("Validate() = %v, want ErrInvalidEvent", err)
			}
		})
	}
	var missing *MetricDataPoint
	if !errors.Is(missing.Validate(), ErrInvalidEvent) {
		t.Fatal("nil metric must be a permanent content error")
	}
}

func TestHistogramValidateChecksBoundsCountsAndAggregates(t *testing.T) {
	for name, change := range map[string]func(*MetricDataPoint){
		"missing count":       func(p *MetricDataPoint) { p.HistCount = nil },
		"negative count":      func(p *MetricDataPoint) { v := int64(-1); p.HistCount = &v },
		"invalid sum":         func(p *MetricDataPoint) { v := math.NaN(); p.HistSum = &v },
		"reversed min max":    func(p *MetricDataPoint) { low, high := 2.0, 1.0; p.HistMin, p.HistMax = &low, &high },
		"reversed bounds":     func(p *MetricDataPoint) { p.HistBuckets = []HistogramBucket{{2, 1}, {1, 1}, {math.Inf(1), 1}} },
		"NaN bound":           func(p *MetricDataPoint) { p.HistBuckets[0].UpperBound = math.NaN() },
		"negative infinity":   func(p *MetricDataPoint) { p.HistBuckets[0].UpperBound = math.Inf(-1) },
		"missing open bucket": func(p *MetricDataPoint) { p.HistBuckets[1].UpperBound = 2 },
		"missing counts":      func(p *MetricDataPoint) { p.HistBuckets[0].Count = 0 },
		"count overflow":      func(p *MetricDataPoint) { p.HistBuckets[0].Count = math.MaxUint64 },
		"invalid temporality": func(p *MetricDataPoint) { p.Temporality = "" },
		"numeric payload":     func(p *MetricDataPoint) { v := 1.0; p.Value = &v },
	} {
		t.Run(name, func(t *testing.T) {
			point := metricHistogram()
			change(&point)
			if err := point.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf("Validate() = %v, want ErrInvalidEvent", err)
			}
		})
	}
}

func TestMetricValidateAcceptsSupportedPayloads(t *testing.T) {
	gauge, histogram := metricGauge(), metricHistogram()
	sum := metricGauge()
	monotonic := false
	sum.MetricType, sum.Temporality, sum.IsMonotonic = MetricTypeSum, "delta", &monotonic
	negative := -1.0
	sum.Value = &negative // Non-monotonic sums can decrease.
	aggregates := metricHistogram()
	aggregates.HistBuckets = nil
	gauge.Exemplars = []MetricExemplar{{OccurredAt: gauge.OccurredAt, Value: 1}}
	for _, point := range []MetricDataPoint{gauge, sum, histogram, aggregates} {
		if err := point.Validate(); err != nil {
			t.Fatalf("%s: %v", point.MetricType, err)
		}
	}
}

func TestMetricSeriesIDIgnoresValuesAndTimes(t *testing.T) {
	first := metricGauge()
	first.Attributes = map[string]any{"route": "/a"}
	later := first
	value := 42.0
	later.Value, later.ID, later.OccurredAt = &value, "another point", first.OccurredAt.Add(time.Hour)
	seriesID := func(point MetricDataPoint) string {
		t.Helper()
		id, err := point.SeriesID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if seriesID(first) != seriesID(later) {
		t.Fatal("a new value or timestamp started a new series")
	}
	empty, missing := first, first
	empty.ResourceAttributes, missing.ResourceAttributes = map[string]any{}, nil
	if seriesID(empty) != seriesID(missing) {
		t.Fatal("nil and empty resource attributes named different series")
	}
	other := first
	other.Attributes = map[string]any{"route": "/b"}
	if seriesID(other) == seriesID(first) || len(seriesID(first)) != 32 {
		t.Fatal("distinct dimensions must have distinct 32-character series IDs")
	}
}

func TestMetricSeriesIDReturnsEncodingErrors(t *testing.T) {
	point := metricGauge()
	point.Attributes = map[string]any{"invalid": make(chan int)}
	if id, err := point.SeriesID(); id != "" || !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("SeriesID() = %q, %v; invalid attributes must not get a shared hash", id, err)
	}
}
