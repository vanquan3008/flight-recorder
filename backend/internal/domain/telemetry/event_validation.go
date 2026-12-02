package telemetry

import (
	"fmt"
	"strings"
)

// Validate checks a normalized event. Protocol decoding and configured limits
// belong to ingest; scope authorization and encoding belong to the adapters.
func (event *Event) Validate() error {
	if event == nil {
		return invalidEvent("event cannot be nil")
	}
	if !ValidUUID(event.ID) || !ValidUUID(event.ProjectID) || !ValidUUID(event.EnvironmentID) {
		return invalidEvent("event, project, and environment IDs must be UUIDs")
	}
	if strings.TrimSpace(event.ServiceName) == "" || event.Timestamp.IsZero() {
		return invalidEvent("service name and timestamp are required")
	}
	if event.Duration < 0 {
		return invalidEvent("event duration must not be negative")
	}
	if event.HTTPStatus != 0 && (event.HTTPStatus < 100 || event.HTTPStatus > 599) {
		return invalidEvent("HTTP status must be between 100 and 599")
	}
	if !validTraceID(event.TraceID, true) || !validSpanID(event.SpanID, true) || !validSpanID(event.ParentSpanID, true) {
		return invalidEvent("trace and span IDs must be nonzero hexadecimal identifiers")
	}
	switch event.Signal {
	case SignalTrace:
		return event.validateSpan()
	case SignalLog:
		if event.Type != EventLog && event.Type != EventException {
			return invalidEvent("log signal requires a log or exception event type")
		}
		if event.SeverityNumber < 0 || event.SeverityNumber > 24 {
			return invalidEvent("log severity number must be between 0 and 24")
		}
		if event.Duration != 0 || event.ParentSpanID != "" || event.SpanKind != 0 || len(event.SpanEvents) != 0 || len(event.SpanLinks) != 0 {
			return invalidEvent("log cannot contain span data")
		}
	default:
		return invalidEvent("unsupported telemetry signal")
	}
	return nil
}

func (event *Event) validateSpan() error {
	switch event.Type {
	case EventHTTPServer, EventHTTPClient, EventException, EventDatabase, EventMessage, EventRPC, EventCustom:
	default:
		return invalidEvent("unsupported span event type")
	}
	if !validTraceID(event.TraceID, false) || !validSpanID(event.SpanID, false) {
		return invalidEvent("span requires trace and span IDs")
	}
	if event.SpanKind < 0 || event.SpanKind > 5 {
		return invalidEvent("unsupported span kind")
	}
	switch event.Status {
	case "UNSET", "OK", "ERROR":
	default:
		return invalidEvent("unsupported span status")
	}
	for _, child := range event.SpanEvents {
		if child.Timestamp.IsZero() {
			return invalidEvent("span event timestamp is required")
		}
	}
	for _, link := range event.SpanLinks {
		if !validTraceID(link.TraceID, false) || !validSpanID(link.SpanID, false) {
			return invalidEvent("span link requires valid trace and span IDs")
		}
	}
	return nil
}

func invalidEvent(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidEvent, message)
}

func validTraceID(value string, optional bool) bool { return validHexID(value, 32, optional) }
func validSpanID(value string, optional bool) bool  { return validHexID(value, 16, optional) }

func validHexID(value string, size int, optional bool) bool {
	if value == "" {
		return optional
	}
	if len(value) != size {
		return false
	}
	nonzero := false
	for _, character := range value {
		if !(character >= '0' && character <= '9' || character >= 'a' && character <= 'f' || character >= 'A' && character <= 'F') {
			return false
		}
		nonzero = nonzero || character != '0'
	}
	return nonzero
}
