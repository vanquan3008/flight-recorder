package traces

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

const (
	testProjectID     = "01900000-0000-7000-8000-000000000001"
	testEnvironmentID = "01900000-0000-7000-8000-000000000002"
)

func databaseSpan() telemetry.Event {
	at := time.Date(2026, 11, 19, 8, 0, 0, 123456789, time.UTC)
	return telemetry.Event{ID: telemetry.DeterministicID(at, "span"), ProjectID: testProjectID, EnvironmentID: testEnvironmentID,
		ServiceName: "api", Signal: telemetry.SignalTrace, Type: telemetry.EventHTTPClient, Timestamp: at, Duration: 1500 * time.Microsecond,
		TraceID: "0123456789abcdef0123456789abcdef", SpanID: "0123456789abcdef", Operation: "SELECT orders", SpanKind: 3, Status: "ERROR",
		RecordAttributes: map[string]any{"db.system": "postgresql", "db.namespace": "orders"},
		SpanEvents:       []telemetry.SpanEvent{{Timestamp: at, Name: "exception"}},
	}
}

func TestEventSpanDerivesColumnsAndKeepsTheEventShape(t *testing.T) {
	event := databaseSpan()
	row, err := eventSpan(event)
	if err != nil {
		t.Fatal(err)
	}
	if !row.EndedAt.Equal(event.Timestamp.Add(event.Duration)) || row.DurationNanos != 1_500_000 || !row.RequestFailed ||
		row.Endpoint != "SELECT orders" || row.DependencyType != "database" || row.DependencyName != "orders" {
		t.Fatalf("derived columns: %+v", row)
	}
	if !strings.Contains(row.SpanEvents, `"Name":"exception"`) || row.SpanLinks != "[]" {
		t.Fatalf("span events and links: events=%s links=%s", row.SpanEvents, row.SpanLinks)
	}
	if row.SpanAttributes["db.system"] != "postgresql" || row.ScopeAttributes == nil || len(row.ScopeAttributes) != 0 {
		t.Fatalf("attributes must be text maps: %+v", row)
	}
}

// The store has no client, so a batch that got as far as writing would panic.
func TestStoreSpansRejectsForeignOrMistypedEventsBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*telemetry.Event){
		"another project":     func(event *telemetry.Event) { event.ProjectID = "01900000-0000-7000-8000-000000000099" },
		"another environment": func(event *telemetry.Event) { event.EnvironmentID = "01900000-0000-7000-8000-000000000099" },
		"a log":               func(event *telemetry.Event) { event.Signal, event.Type = telemetry.SignalLog, telemetry.EventLog },
		"no trace ID":         func(event *telemetry.Event) { event.TraceID = "" },
	} {
		bad := databaseSpan()
		change(&bad)
		err := New(nil).StoreSpans(context.Background(), testProjectID, testEnvironmentID, []telemetry.Event{databaseSpan(), bad})
		if !errors.Is(err, telemetry.ErrInvalidEvent) {
			t.Errorf("%s: want a permanent content failure, got %v", name, err)
		}
	}
}
