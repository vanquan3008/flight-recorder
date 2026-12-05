package pgtest

import (
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func Span(scope config.IngestionConfig, service string, at time.Time, spanID, parent string) telemetry.Event {
	return telemetry.Event{ID: telemetry.DeterministicID(at, "flow-span", scope.ProjectID, spanID), ProjectID: scope.ProjectID, Environment: scope.EnvironmentName, ServiceName: service, Type: telemetry.EventRPC, Signal: telemetry.SignalTrace, Timestamp: at, Duration: 100 * time.Millisecond, Status: "OK", Operation: "work", SpanKind: 2, TraceID: "11111111111111111111111111111111", SpanID: spanID, ParentSpanID: parent, Attributes: map[string]any{}, ResourceAttributes: map[string]any{}, ScopeAttributes: map[string]any{}, RecordAttributes: map[string]any{}}
}

func FailingSpan(scope config.IngestionConfig, at time.Time, spanID, message string) telemetry.Event {
	event := Span(scope, "api", at, spanID, "")
	event.Status, event.ErrorMessage = "ERROR", message
	return event
}
