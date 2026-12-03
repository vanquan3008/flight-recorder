package chtest

import (
	"fmt"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry/telemetrytest"
)

const PagingTraceID = "22222222222222222222222222222222"

func ServerSpan(at time.Time, identity, service string, duration time.Duration, status string) telemetry.Event {
	span := Span(at, identity)
	span.TraceID = fmt.Sprintf("%032x", at.UnixNano())
	span.ServiceName, span.SpanKind, span.Duration, span.Status, span.Operation = service, 2, duration, status, "GET /orders"
	span.RecordAttributes = map[string]any{"http.route": "/orders", "http.request.method": "GET"}
	return span
}

func MetricPoint(at time.Time, name string, value float64, identity ...string) telemetry.MetricDataPoint {
	return telemetry.MetricDataPoint{ID: telemetry.DeterministicID(at, append([]string{"metric", name}, identity...)...), ProjectID: Project,
		EnvironmentID: Environment, ServiceName: "worker", MetricName: name, MetricType: telemetry.MetricTypeGauge, OccurredAt: at, Value: &value}
}

// Span is a failed database span of 1.5 ms in the test project.
func Span(at time.Time, identity string) telemetry.Event {
	return telemetry.Event{ID: telemetry.DeterministicID(at, identity), ProjectID: telemetrytest.Project, EnvironmentID: telemetrytest.Environment,
		ServiceName: "api", Signal: telemetry.SignalTrace, Type: telemetry.EventHTTPClient, Timestamp: at, Duration: 1500 * time.Microsecond,
		TraceID: "0123456789abcdef0123456789abcdef", SpanID: "0123456789abcdef", Operation: "SELECT orders", SpanKind: 3, Status: "ERROR",
		RecordAttributes: map[string]any{"db.system": "postgresql", "db.namespace": "orders"},
		SpanEvents:       []telemetry.SpanEvent{{Timestamp: at, Name: "exception", Attributes: map[string]any{"exception.type": "Timeout"}}},
	}
}

// Log is an INFO log record in the test project.
func Log(at time.Time, identity string) telemetry.Event {
	return telemetry.Event{ID: telemetry.DeterministicID(at, identity), ProjectID: telemetrytest.Project, EnvironmentID: telemetrytest.Environment,
		ServiceName: "api", Signal: telemetry.SignalLog, Type: telemetry.EventLog, Timestamp: at, SeverityNumber: 9,
		LogBody: map[string]any{"message": "đặt hàng\t\"ok\""}, RecordAttributes: map[string]any{"request.id": "r1"}}
}

func FlowSpan(service string, at time.Time, spanID, parent string) telemetry.Event {
	return telemetry.Event{ID: telemetry.DeterministicID(at, "flow-span", spanID), ProjectID: Project, EnvironmentID: Environment,
		ServiceName: service, Type: telemetry.EventRPC, Signal: telemetry.SignalTrace, Timestamp: at, Duration: 100 * time.Millisecond,
		Status: "OK", Operation: "work", SpanKind: 2, TraceID: "11111111111111111111111111111111", SpanID: spanID, ParentSpanID: parent}
}
