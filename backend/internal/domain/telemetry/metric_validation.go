package telemetry

import (
	"math"
	"strings"
)

// Validate checks the recorded metric representation supported by TracePilot.
// Histograms may contain aggregates alone (including normalized summaries).
func (point *MetricDataPoint) Validate() error {
	if point == nil {
		return invalidEvent("metric point cannot be nil")
	}
	if !ValidUUID(point.ID) || !ValidUUID(point.ProjectID) || !ValidUUID(point.EnvironmentID) {
		return invalidEvent("metric, project, and environment IDs must be UUIDs")
	}
	if strings.TrimSpace(point.MetricName) == "" || strings.TrimSpace(point.ServiceName) == "" || point.OccurredAt.IsZero() {
		return invalidEvent("metric name, service name, and timestamp are required")
	}
	if !point.StartedAt.IsZero() && point.StartedAt.After(point.OccurredAt) {
		return invalidEvent("metric start must not follow its timestamp")
	}
	if point.Flags&1 != 0 {
		return invalidEvent("metric point has no recorded value")
	}
	switch point.MetricType {
	case MetricTypeGauge, MetricTypeSum:
		if point.Value == nil || !finite(*point.Value) {
			return invalidEvent("numeric metric requires a finite value")
		}
		if point.HistCount != nil || point.HistSum != nil || point.HistMin != nil || point.HistMax != nil || len(point.HistBuckets) > 0 {
			return invalidEvent("numeric metric cannot contain histogram aggregates")
		}
		if point.MetricType == MetricTypeGauge {
			if point.IsMonotonic != nil || point.Temporality != "" {
				return invalidEvent("gauge cannot have sum metadata")
			}
		} else if point.IsMonotonic == nil || !validMetricTemporality(point.Temporality) || (*point.IsMonotonic && *point.Value < 0) {
			return invalidEvent("sum monotonicity, temporality, or value is invalid")
		}
	case MetricTypeHistogram:
		if point.Value != nil || point.IsMonotonic != nil || !validMetricTemporality(point.Temporality) {
			return invalidEvent("histogram metadata is invalid")
		}
		if err := point.validateHistogram(); err != nil {
			return err
		}
	default:
		return invalidEvent("unsupported metric type")
	}
	for _, exemplar := range point.Exemplars {
		if exemplar.OccurredAt.IsZero() || !finite(exemplar.Value) || !validTraceID(exemplar.TraceID, true) || !validSpanID(exemplar.SpanID, true) {
			return invalidEvent("metric exemplar timestamp, value, or identity is invalid")
		}
	}
	return nil
}

func (point *MetricDataPoint) validateHistogram() error {
	if point.HistCount == nil || *point.HistCount < 0 {
		return invalidEvent("histogram requires a nonnegative count")
	}
	for _, value := range []*float64{point.HistSum, point.HistMin, point.HistMax} {
		if value != nil && !finite(*value) {
			return invalidEvent("histogram aggregates must be finite")
		}
	}
	if point.HistMin != nil && point.HistMax != nil && *point.HistMin > *point.HistMax {
		return invalidEvent("histogram minimum must not exceed maximum")
	}
	if len(point.HistBuckets) == 0 {
		return nil
	}
	remaining := uint64(*point.HistCount)
	for index, bucket := range point.HistBuckets {
		if math.IsNaN(bucket.UpperBound) || math.IsInf(bucket.UpperBound, -1) ||
			(index > 0 && bucket.UpperBound <= point.HistBuckets[index-1].UpperBound) || bucket.Count > remaining {
			return invalidEvent("histogram bucket bounds or counts are invalid")
		}
		remaining -= bucket.Count
	}
	if remaining != 0 || !math.IsInf(point.HistBuckets[len(point.HistBuckets)-1].UpperBound, 1) {
		return invalidEvent("histogram buckets must cover the count and end at positive infinity")
	}
	return nil
}

func finite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func validMetricTemporality(value string) bool { return value == "delta" || value == "cumulative" }
