package pipeline

import "github.com/vanquan3008/tracepilot/internal/domain/telemetry"

// Estimates charge records against the byte budgets. They approximate memory rather than measure it:
// the length of every text that senders control, plus a fixed cost per record and per entry.
const (
	eventBaseBytes       int64 = 256
	metricBaseBytes      int64 = 1024
	exemplarBytes        int64 = 128
	histogramBucketBytes int64 = 16
	spanEntryBytes       int64 = 32
	mapEntryBytes        int64 = 16
	sliceEntryBytes      int64 = 16
	numberBytes          int64 = 8
	unknownValueBytes    int64 = 32

	maxEstimateDepth = 32
)

func estimateEventBytes(event telemetry.Event) int64 {
	total := eventBaseBytes + textBytes(
		event.ID, event.ProjectID, event.EnvironmentID, event.Environment,
		event.ServiceName, event.ServiceVersion,
		event.TraceID, event.SpanID, event.ParentSpanID, event.RequestID,
		string(event.Type), event.Severity, event.Status, event.Operation,
		event.ErrorType, event.ErrorMessage, event.Stacktrace,
		event.ResourceSchemaURL, event.ScopeName, event.ScopeVersion, event.ScopeSchemaURL,
		event.TraceState, event.StatusMessage, event.LogEventName,
	)
	total += estimateValueBytes(event.Attributes, 0)
	total += estimateValueBytes(event.ResourceAttributes, 0)
	total += estimateValueBytes(event.ScopeAttributes, 0)
	total += estimateValueBytes(event.RecordAttributes, 0)
	total += estimateValueBytes(event.LogBody, 0)
	for _, child := range event.SpanEvents {
		total += spanEntryBytes + textBytes(child.Name) + estimateValueBytes(child.Attributes, 0)
	}
	for _, link := range event.SpanLinks {
		total += spanEntryBytes + textBytes(link.TraceID, link.SpanID, link.TraceState) + estimateValueBytes(link.Attributes, 0)
	}
	return total
}

func estimateMetricBytes(point telemetry.MetricDataPoint) int64 {
	total := metricBaseBytes + textBytes(
		point.ID, point.ProjectID, point.EnvironmentID, point.MetricName, point.MetricUnit,
		string(point.MetricType), point.ServiceName, point.ServiceVersion, point.Temporality,
		point.ScopeName, point.ScopeVersion,
	)
	total += int64(len(point.HistBuckets)) * histogramBucketBytes
	total += estimateValueBytes(point.Attributes, 0)
	total += estimateValueBytes(point.ResourceAttributes, 0)
	total += estimateValueBytes(point.ScopeAttributes, 0)
	for _, exemplar := range point.Exemplars {
		total += exemplarBytes + textBytes(exemplar.TraceID, exemplar.SpanID) + estimateValueBytes(exemplar.Attributes, 0)
	}
	return total
}

func textBytes(values ...string) int64 {
	var total int64
	for _, value := range values {
		total += int64(len(value))
	}
	return total
}

// estimateValueBytes covers the types ingest normalizes attributes and log bodies to.
func estimateValueBytes(value any, depth int) int64 {
	if depth >= maxEstimateDepth {
		return unknownValueBytes
	}
	switch typed := value.(type) {
	case nil:
		return 0
	case string:
		return int64(len(typed))
	case bool, int, int64, float64:
		return numberBytes
	case map[string]any:
		var total int64
		for key, nested := range typed {
			total += mapEntryBytes + int64(len(key)) + estimateValueBytes(nested, depth+1)
		}
		return total
	case []any:
		var total int64
		for _, nested := range typed {
			total += sliceEntryBytes + estimateValueBytes(nested, depth+1)
		}
		return total
	default:
		return unknownValueBytes
	}
}
