package query

import (
	"encoding/json"
	"fmt"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// LogRecordOf gives live and stored logs the same response contract.
func LogRecordOf(event telemetry.Event) (LogRecord, error) {
	body, err := json.Marshal(event.LogBody)
	if err != nil {
		return LogRecord{}, fmt.Errorf("encode log body: %w", telemetry.ErrInvalidEvent)
	}
	resource, err := attributeJSON(event.ResourceAttributes)
	if err != nil {
		return LogRecord{}, err
	}
	scope, err := attributeJSON(event.ScopeAttributes)
	if err != nil {
		return LogRecord{}, err
	}
	attributes, err := attributeJSON(event.RecordAttributes)
	if err != nil {
		return LogRecord{}, err
	}
	record := LogRecord{
		EventID: event.ID, OccurredAt: event.Timestamp.UTC(), TraceID: event.TraceID, SpanID: event.SpanID,
		TraceFlags: int64(event.TraceFlags), SeverityNumber: event.SeverityNumber, SeverityText: event.Severity,
		Body: body, EventName: event.LogEventName, ServiceName: event.ServiceName, ServiceVersion: event.ServiceVersion,
		ResourceSchemaURL: event.ResourceSchemaURL, ResourceAttributes: resource,
		ScopeName: event.ScopeName, ScopeVersion: event.ScopeVersion, ScopeSchemaURL: event.ScopeSchemaURL,
		ScopeAttributes: scope, Attributes: attributes, DroppedAttributesCount: event.DroppedAttributes,
	}
	if !event.ObservedTimestamp.IsZero() {
		observed := event.ObservedTimestamp.UTC()
		record.ObservedAt = &observed
	}
	return record, nil
}

func attributeJSON(values map[string]any) (json.RawMessage, error) {
	text, err := AttributeText(values)
	if err != nil {
		return nil, err
	}
	return json.Marshal(text)
}

// AttributeText returns attribute values as the text that is stored, shown, and filtered on: strings as
// they are, other values as JSON, null as "". The OpenTelemetry ClickHouse exporter does the same.
func AttributeText(values map[string]any) (map[string]string, error) {
	result := make(map[string]string, len(values))
	for key, value := range values {
		switch typed := value.(type) {
		case nil:
			result[key] = ""
		case string:
			result[key] = typed
		default:
			encoded, err := json.Marshal(typed)
			if err != nil {
				return nil, fmt.Errorf("encode attribute: %w", telemetry.ErrInvalidEvent)
			}
			result[key] = string(encoded)
		}
	}
	return result, nil
}
