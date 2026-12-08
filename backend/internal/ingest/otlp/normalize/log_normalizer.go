package normalize

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

var errLogBodyLimit = errors.New("log body exceeds byte limit")

// logRecord falls back to the observed time; a body over the body limit rejects the record.
func (normalizer *Normalizer) logRecord(resource *resourcepb.Resource, resourceSchemaURL string, scope *commonpb.InstrumentationScope, scopeSchemaURL string, record *logspb.LogRecord) (telemetry.Event, error) {
	attributes := newAttributeBuilder(normalizer)
	if addError := attributes.addAll(resource.GetAttributes(), scope.GetAttributes(), record.GetAttributes()); addError != nil {
		return telemetry.Event{}, addError
	}
	body, bodyText, bodyError := normalizer.logBody(record.GetBody())
	if bodyError != nil {
		return telemetry.Event{}, bodyError
	}
	if textError := normalizer.validateText(resourceSchemaURL, scope.GetName(), scope.GetVersion(), scopeSchemaURL, record.GetSeverityText(), record.GetEventName()); textError != nil {
		return telemetry.Event{}, textError
	}
	origin, originError := normalizer.source(resource, resourceSchemaURL, scope, scopeSchemaURL, record.GetAttributes())
	if originError != nil {
		return telemetry.Event{}, originError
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
	if errorMessage == "" && isErrorSeverity(record.GetSeverityText(), record.GetSeverityNumber().String()) {
		errorMessage = bodyText
	}
	severity := strings.TrimSpace(record.GetSeverityText())
	if severity == "" {
		severity = strings.TrimPrefix(record.GetSeverityNumber().String(), "SEVERITY_NUMBER_")
	}
	event := telemetry.Event{
		TraceID:           traceID,
		SpanID:            spanID,
		Type:              eventType,
		Timestamp:         timestamp,
		Severity:          severity,
		Operation:         scope.GetName(),
		ErrorType:         failure.errorType,
		ErrorMessage:      errorMessage,
		Stacktrace:        failure.stacktrace,
		Signal:            telemetry.SignalLog,
		TraceFlags:        record.GetFlags(),
		ObservedTimestamp: unixNanos(record.GetObservedTimeUnixNano()),
		SeverityNumber:    int32(record.GetSeverityNumber()),
		DroppedAttributes: record.GetDroppedAttributesCount(),
		LogBody:           body,
		LogEventName:      record.GetEventName(),
	}
	normalizer.stamp(&event, origin, attributes.values)
	identity, identityError := json.Marshal([]any{origin.resourceAttributes, origin.scopeAttributes, origin.recordAttributes, body})
	if identityError != nil {
		return telemetry.Event{}, identityError
	}
	event.ID = telemetry.DeterministicID(
		timestamp,
		timestamp.Format(time.RFC3339Nano),
		normalizer.configuration.ProjectID,
		normalizer.configuration.EnvironmentID,
		event.ServiceName,
		resourceSchemaURL,
		scope.GetName(),
		scope.GetVersion(),
		scopeSchemaURL,
		traceID,
		spanID,
		record.GetSeverityNumber().String(),
		record.GetSeverityText(),
		record.GetEventName(),
		strconv.FormatUint(record.GetObservedTimeUnixNano(), 10),
		strconv.FormatUint(uint64(record.GetFlags()), 10),
		strconv.FormatUint(uint64(record.GetDroppedAttributesCount()), 10),
		string(identity),
	)
	if validationError := event.Validate(); validationError != nil {
		return telemetry.Event{}, validationError
	}
	return event, nil
}

// logBody converts a body under its own byte limit, and returns the text that describes it.
func (normalizer *Normalizer) logBody(raw *commonpb.AnyValue) (body any, text string, err error) {
	limit := normalizer.configuration.MaxLogBodyBytes
	if len(raw.GetStringValue()) > limit {
		return nil, "", errLogBodyLimit
	}
	bodyNormalizer := *normalizer
	bodyNormalizer.configuration.MaxAttributeValueBytes = limit
	body, err = newAttributeBuilder(&bodyNormalizer).value(raw, 0)
	if err != nil {
		return nil, "", err
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, "", errors.New("log body is invalid")
	}
	if len(encoded) > limit {
		return nil, "", errLogBodyLimit
	}
	switch typed := body.(type) {
	case nil:
		return nil, "", nil
	case string:
		return typed, typed, nil
	default:
		return body, string(encoded), nil
	}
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
