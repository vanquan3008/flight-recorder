package telemetry

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func validEvent() Event {
	at := time.Date(2026, 11, 19, 8, 0, 0, 0, time.UTC)
	return Event{
		ID: DeterministicID(at, "span"), ProjectID: "01900000-0000-7000-8000-000000000001",
		EnvironmentID: "01900000-0000-7000-8000-000000000002", ServiceName: "api",
		Signal: SignalTrace, Type: EventCustom, Timestamp: at, Status: "UNSET",
		TraceID: "0123456789abcdef0123456789abcdef", SpanID: "0123456789abcdef",
	}
}

func TestEventValidateRejectsInvalidNormalizedRecords(t *testing.T) {
	for name, change := range map[string]func(*Event){
		"event identity":       func(e *Event) { e.ID = "invalid" },
		"project identity":     func(e *Event) { e.ProjectID = "" },
		"environment identity": func(e *Event) { e.EnvironmentID = "" },
		"blank service":        func(e *Event) { e.ServiceName = " \t" },
		"timestamp":            func(e *Event) { e.Timestamp = time.Time{} },
		"negative duration":    func(e *Event) { e.Duration = -1 },
		"unknown signal":       func(e *Event) { e.Signal = "METRIC" },
		"missing signal":       func(e *Event) { e.Signal = "" },
		"unknown type":         func(e *Event) { e.Type = "OTHER" },
		"log type on trace":    func(e *Event) { e.Type = EventLog },
		"missing trace ID":     func(e *Event) { e.TraceID = "" },
		"zero trace ID":        func(e *Event) { e.TraceID = strings.Repeat("0", 32) },
		"missing span ID":      func(e *Event) { e.SpanID = "" },
		"zero span ID":         func(e *Event) { e.SpanID = strings.Repeat("0", 16) },
		"malformed span ID":    func(e *Event) { e.SpanID = "not-hexadecimal!" },
		"zero parent ID":       func(e *Event) { e.ParentSpanID = strings.Repeat("0", 16) },
		"span kind":            func(e *Event) { e.SpanKind = 6 },
		"span status":          func(e *Event) { e.Status = "STATUS_CODE_9" },
		"HTTP status":          func(e *Event) { e.HTTPStatus = 600 },
		"span event timestamp": func(e *Event) { e.SpanEvents = []SpanEvent{{Name: "exception"}} },
		"span link":            func(e *Event) { e.SpanLinks = []SpanLink{{TraceID: e.TraceID}} },
	} {
		t.Run(name, func(t *testing.T) {
			event := validEvent()
			change(&event)
			if err := event.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf("Validate() = %v, want ErrInvalidEvent", err)
			}
		})
	}
	var missing *Event
	if !errors.Is(missing.Validate(), ErrInvalidEvent) {
		t.Fatal("nil event must be a permanent content error")
	}
}

func TestEventValidateKeepsTraceAndLogContractsSeparate(t *testing.T) {
	span := validEvent()
	span.SpanEvents = []SpanEvent{{Name: "exception", Timestamp: span.Timestamp}}
	span.SpanLinks = []SpanLink{{TraceID: span.TraceID, SpanID: span.SpanID}}
	if err := span.Validate(); err != nil {
		t.Fatal(err)
	}
	log := validEvent()
	log.Signal, log.Type, log.TraceID, log.SpanID, log.Status = SignalLog, EventLog, "", "", ""
	for _, severity := range []int32{0, 9, 24} {
		log.SeverityNumber = severity
		if err := log.Validate(); err != nil {
			t.Fatalf("uncorrelated log at severity %d: %v", severity, err)
		}
	}
	for name, change := range map[string]func(*Event){
		"trace type":        func(e *Event) { e.Type = EventCustom },
		"negative severity": func(e *Event) { e.SeverityNumber = -1 },
		"unknown severity":  func(e *Event) { e.SeverityNumber = 25 },
		"duration":          func(e *Event) { e.Duration = time.Second },
		"span kind":         func(e *Event) { e.SpanKind = 3 },
	} {
		t.Run(name, func(t *testing.T) {
			bad := log
			change(&bad)
			if err := bad.Validate(); !errors.Is(err, ErrInvalidEvent) {
				t.Fatalf("Validate() = %v", err)
			}
		})
	}
}
