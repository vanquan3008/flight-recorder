package failures

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func TestFailureRowKeepsTheNormalizedFields(t *testing.T) {
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	event := telemetry.Event{ID: "id", ProjectID: "p", EnvironmentID: "e", Timestamp: at, ServiceName: "checkout",
		TraceID: "trace", Type: telemetry.EventHTTPServer, Operation: "POST /pay", ErrorType: "Timeout",
		ErrorMessage: "upstream timed out", HTTPStatus: 503}
	row := failureRow(event)
	if row.OccurredAt.Location() != time.UTC || !row.OccurredAt.Equal(at) || row.EventType != "HTTP_SERVER" || row.HTTPStatus != 503 {
		t.Fatalf("row = %+v", row)
	}
	if row.Fingerprint != incident.Fingerprint(event) || row.Stacktrace != "" {
		t.Fatalf("grouping = %q / %q, want the incident fingerprint and no stack", row.Fingerprint, row.Stacktrace)
	}
	event.Stacktrace = "Error: declined\n    at charge (/app/pay.js:3:9)"
	if row := failureRow(event); row.Stacktrace != event.Stacktrace || row.Fingerprint != incident.Fingerprint(event) {
		t.Fatalf("stack row = %+v", row)
	}
	for _, status := range []int{-1, 70000} {
		event.HTTPStatus = status
		if row := failureRow(event); row.HTTPStatus != 0 {
			t.Fatalf("status %d stored as %d, want 0", status, row.HTTPStatus)
		}
	}
}

func TestFailureRecordOmitsAMissingStatus(t *testing.T) {
	if event := (failureRecord{ID: "id"}).event(); event.HTTPStatus != nil {
		t.Fatalf("status = %v, want none", *event.HTTPStatus)
	}
	if event := (failureRecord{ID: "id", HTTPStatus: 502}).event(); event.HTTPStatus == nil || *event.HTTPStatus != 502 {
		t.Fatalf("status = %v, want 502", event.HTTPStatus)
	}
}

func TestStoreFailuresRejectsAnotherScope(t *testing.T) {
	project, environment := "01900000-0000-7000-8000-000000000001", "01900000-0000-7000-8000-000000000002"
	store := &Failures{}
	err := store.StoreFailures(context.Background(), project, environment, []telemetry.Event{{ProjectID: project, EnvironmentID: "other"}})
	if !errors.Is(err, telemetry.ErrInvalidEvent) {
		t.Fatalf("err = %v, want an invalid event", err)
	}
}

func TestFailureEventsSkipsInvalidIDsWithoutAQuery(t *testing.T) {
	store := &Failures{}
	events, err := store.FailureEvents(context.Background(), "project", "environment", []string{"not-a-uuid"}, time.Now(), time.Now())
	if err != nil || events != nil {
		t.Fatalf("events=%v err=%v, want nothing without touching ClickHouse", events, err)
	}
}
