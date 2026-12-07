package normalize

import (
	"encoding/json"
	"errors"
	"strconv"
	"time"

	metricspb "go.opentelemetry.io/proto/otlp/metrics/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func temporalityName(temporality metricspb.AggregationTemporality) string {
	if temporality == metricspb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA {
		return "delta"
	}
	return "cumulative"
}

// metricPointID includes the complete series identity and sample payload, so
// retries remain idempotent without collapsing distinct samples.
func metricPointID(point telemetry.MetricDataPoint) (string, error) {
	attributes, attributesError := encodeAttributes(point.Attributes)
	resourceAttributes, resourceError := encodeAttributes(point.ResourceAttributes)
	scopeAttributes, scopeError := encodeAttributes(point.ScopeAttributes)
	exemplars, exemplarsError := json.Marshal(point.Exemplars)
	if err := errors.Join(attributesError, resourceError, scopeError, exemplarsError); err != nil {
		return "", err
	}
	identity := []string{
		"metric", point.ProjectID, point.EnvironmentID, point.MetricName,
		point.MetricUnit, string(point.MetricType), point.ServiceName,
		point.ServiceVersion, point.OccurredAt.Format(time.RFC3339Nano),
		point.Temporality, attributes, resourceAttributes,
		point.ScopeName, point.ScopeVersion, string(exemplars),
	}
	if !point.StartedAt.IsZero() {
		identity = append(identity, "start="+point.StartedAt.Format(time.RFC3339Nano))
	}
	if point.Flags != 0 {
		identity = append(identity, "flags="+strconv.FormatUint(uint64(point.Flags), 10))
	}
	if scopeAttributes != "" {
		identity = append(identity, "scope="+scopeAttributes)
	}
	if point.Value != nil {
		identity = append(identity, "value="+strconv.FormatFloat(*point.Value, 'g', -1, 64))
	}
	if point.IsMonotonic != nil {
		identity = append(identity, "monotonic="+strconv.FormatBool(*point.IsMonotonic))
	}
	if point.HistCount != nil {
		identity = append(identity, "count="+strconv.FormatInt(*point.HistCount, 10))
	}
	if point.HistSum != nil {
		identity = append(identity, "sum="+strconv.FormatFloat(*point.HistSum, 'g', -1, 64))
	}
	if point.HistMin != nil {
		identity = append(identity, "min="+strconv.FormatFloat(*point.HistMin, 'g', -1, 64))
	}
	if point.HistMax != nil {
		identity = append(identity, "max="+strconv.FormatFloat(*point.HistMax, 'g', -1, 64))
	}
	for _, bucket := range point.HistBuckets {
		identity = append(identity, "bucket="+strconv.FormatFloat(bucket.UpperBound, 'g', -1, 64)+":"+strconv.FormatUint(bucket.Count, 10))
	}
	return telemetry.DeterministicID(point.OccurredAt, identity...), nil
}

func encodeAttributes(attributes map[string]any) (string, error) {
	if len(attributes) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(attributes)
	return string(encoded), err
}
