package normalize

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// logSource is a source with its attributes as JSON, which every log record of the group adds to its ID.
type logSource struct {
	*source
	identity string
}

func (normalizer *Normalizer) logSource(resource *resourcepb.Resource, resourceSchemaURL string, scope *commonpb.InstrumentationScope, scopeSchemaURL string) (*logSource, error) {
	origin, originError := normalizer.source(resource, resourceSchemaURL, scope, scopeSchemaURL)
	if originError != nil {
		return nil, originError
	}
	identity, identityError := json.Marshal([]any{origin.resourceAttributes, origin.scopeAttributes})
	if identityError != nil {
		return nil, identityError
	}
	return &logSource{source: origin, identity: string(identity[1 : len(identity)-1])}, nil
}

// logRecord falls back to the observed time. Limits shorten a record, and only one without a usable time,
// severity number, trace or span ID is rejected.
func (normalizer *Normalizer) logRecord(origin *logSource, record *logspb.LogRecord) (telemetry.Event, error) {
	normalizer = normalizer.repairing()
	severityText, eventName := normalizer.label(record.GetSeverityText()), normalizer.label(record.GetEventName())
	own, ownError := normalizer.repairedAttributes(record.GetAttributes())
	if ownError != nil {
		return telemetry.Event{}, ownError
	}
	body, bodyText, bodyError := normalizer.logBody(record.GetBody())
	if bodyError != nil {
		return telemetry.Event{}, bodyError
	}
	if !validLogRecord(record) {
		return telemetry.Event{}, errors.New("log identity, severity or timestamp is invalid")
	}
	timestamp := unixNanos(logTimestamp(record))
	traceID := hex.EncodeToString(record.GetTraceId())
	spanID := hex.EncodeToString(record.GetSpanId())
	failure := normalizer.exceptionFrom(record.GetAttributes())
	eventType := telemetry.EventLog
	if failure.described() {
		eventType = telemetry.EventException
	}
	errorMessage := failure.message
	if errorMessage == "" && isErrorSeverity(severityText, record.GetSeverityNumber().String()) {
		errorMessage = bodyText
	}
	severity := strings.TrimSpace(severityText)
	if severity == "" {
		severity = strings.TrimPrefix(record.GetSeverityNumber().String(), "SEVERITY_NUMBER_")
	}
	event := telemetry.Event{
		TraceID:           traceID,
		SpanID:            spanID,
		Type:              eventType,
		Timestamp:         timestamp,
		Severity:          severity,
		Operation:         origin.scope.GetName(),
		ErrorType:         failure.errorType,
		ErrorMessage:      errorMessage,
		Stacktrace:        failure.stacktrace,
		Signal:            telemetry.SignalLog,
		TraceFlags:        record.GetFlags(),
		ObservedTimestamp: unixNanos(record.GetObservedTimeUnixNano()),
		SeverityNumber:    int32(record.GetSeverityNumber()),
		DroppedAttributes: record.GetDroppedAttributesCount() + own.dropped + origin.droppedAttributes,
		LogBody:           body,
		LogEventName:      eventName,
	}
	normalizer.stamp(&event, origin.source, own.values, origin.merged(own.values))
	identity, identityError := json.Marshal([]any{own.values, body})
	if identityError != nil {
		return telemetry.Event{}, identityError
	}
	event.ID = telemetry.DeterministicID(timestamp, append([]string{
		timestamp.Format(time.RFC3339Nano),
		normalizer.configuration.ProjectID,
		normalizer.configuration.EnvironmentID,
		event.ServiceName,
		origin.resourceSchemaURL,
		origin.scope.GetName(),
		origin.scope.GetVersion(),
		origin.scopeSchemaURL,
		traceID,
		spanID,
		record.GetSeverityNumber().String(),
		severityText,
		eventName,
		strconv.FormatUint(record.GetObservedTimeUnixNano(), 10),
		strconv.FormatUint(uint64(record.GetFlags()), 10),
		strconv.FormatUint(uint64(record.GetDroppedAttributesCount()), 10),
		"[" + origin.identity + "," + string(identity[1:]),
	}, slices.Concat(origin.lost, normalizer.repairs.identity())...)...)
	if validationError := event.Validate(); validationError != nil {
		return telemetry.Event{}, validationError
	}
	return event, nil
}

// logBody converts a body, cuts it to its own byte limit, and returns the text that describes it. A
// structured body over the limit becomes its JSON text, cut.
func (normalizer *Normalizer) logBody(raw *commonpb.AnyValue) (body any, text string, err error) {
	limit := normalizer.configuration.MaxLogBodyBytes
	bodyNormalizer := *normalizer
	bodyNormalizer.configuration.MaxAttributeValueBytes = limit
	body, err = newAttributeBuilder(&bodyNormalizer).value(raw, 0)
	if err != nil {
		return nil, "", err
	}
	if body == nil {
		return nil, "", nil
	}
	if typed, isText := body.(string); isText {
		text = normalizer.repairs.cut(typed, limit)
		return text, text, nil
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, "", errors.New("log body is invalid")
	}
	if len(encoded) > limit {
		text = normalizer.repairs.cut(string(encoded), limit)
		return text, text, nil
	}
	return body, string(encoded), nil
}

func logTimestamp(record *logspb.LogRecord) uint64 {
	if record.GetTimeUnixNano() != 0 {
		return record.GetTimeUnixNano()
	}
	return record.GetObservedTimeUnixNano()
}

func validLogRecord(record *logspb.LogRecord) bool {
	timestamp, severity := logTimestamp(record), record.GetSeverityNumber()
	return timestamp != 0 && timestamp <= maxSignedNanoseconds &&
		record.GetObservedTimeUnixNano() <= maxSignedNanoseconds &&
		severity >= 0 && severity <= logspb.SeverityNumber_SEVERITY_NUMBER_FATAL4 &&
		validIdentifier(record.GetTraceId(), 16, true) &&
		validIdentifier(record.GetSpanId(), 8, true)
}
