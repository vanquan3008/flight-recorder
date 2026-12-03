package chtest

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// ReadFixture stores one trace: an api SERVER root, an orders SERVER child and
// an orders database CLIENT call, plus an orphan span from a second trace.
func ReadFixture(t *testing.T, store *Fixture, at time.Time) (root, child, query_ telemetry.Event) {
	t.Helper()
	span := func(identity, service, spanID, parent string, kind int32, offset, duration time.Duration) telemetry.Event {
		event := Span(at.Add(offset), identity)
		event.ServiceName, event.SpanID, event.ParentSpanID, event.SpanKind, event.Duration = service, spanID, parent, kind, duration
		event.TraceID, event.Status, event.Operation, event.RecordAttributes = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "OK", "GET /orders", map[string]any{"http.route": "/orders"}
		return event
	}
	root = span("root", "api", "1111111111111111", "", 2, 0, 40*time.Millisecond)
	child = span("child", "orders", "2222222222222222", root.SpanID, 2, time.Millisecond, 30*time.Millisecond)
	query_ = span("query", "orders", "3333333333333333", child.SpanID, 3, 2*time.Millisecond, 250*time.Microsecond)
	query_.Status, query_.Operation = "ERROR", "SELECT orders"
	query_.RecordAttributes = map[string]any{"db.system": "postgresql", "db.namespace": "orders"}
	orphan := span("orphan", "worker", "4444444444444444", "9999999999999999", 1, 3*time.Millisecond, time.Millisecond)
	orphan.TraceID = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	for range 2 { // a retried batch must not double any count
		if err := store.StoreSpans(context.Background(), Project, Environment, []telemetry.Event{root, child, query_, orphan}); err != nil {
			t.Fatal(err)
		}
	}
	return root, child, query_
}

func StoreSpans(t *testing.T, store *Fixture, spans ...telemetry.Event) {
	t.Helper()
	if err := store.StoreSpans(context.Background(), Project, Environment, spans); err != nil {
		t.Fatal(err)
	}
}
