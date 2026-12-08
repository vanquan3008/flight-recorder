package failures_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestFailureEventsKeepTheirGroupingIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	at := time.Now().UTC().Truncate(time.Millisecond)
	stack := "java.lang.IllegalStateException: declined\n\tat com.example.pay.PaymentService.charge(PaymentService.java:88)"
	event := telemetry.Event{
		ID: telemetry.DeterministicID(at, "grouping"), ProjectID: chtest.Project, EnvironmentID: chtest.Environment,
		ServiceName: "checkout", TraceID: "0102030405060708090a0b0c0d0e0f10", SpanID: "0102030405060708",
		Type: telemetry.EventException, Signal: telemetry.SignalTrace, Status: "ERROR", Timestamp: at,
		ErrorType: "java.lang.IllegalStateException", ErrorMessage: "declined", Stacktrace: stack,
	}
	if err := store.StoreFailures(ctx, chtest.Project, chtest.Environment, []telemetry.Event{event}); err != nil {
		t.Fatal(err)
	}
	type grouping struct {
		Fingerprint string `ch:"fingerprint"`
		Stacktrace  string `ch:"stacktrace"`
	}
	rows, err := client.QueryRows[grouping](ctx, store.Raw, "SELECT fingerprint, stacktrace FROM tracepilot_failure_events", nil)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
	if rows[0].Fingerprint != incident.Fingerprint(event) || rows[0].Stacktrace != stack {
		t.Fatalf("stored grouping = %+v, want fingerprint %s and the stack trace", rows[0], incident.Fingerprint(event))
	}
	latest, found, err := store.LatestFailure(ctx, chtest.Project, chtest.Environment, incident.Fingerprint(event), at.Add(-time.Hour), at.Add(time.Microsecond))
	if err != nil || !found || latest.EventID != event.ID || latest.Stacktrace != stack {
		t.Fatalf("latest = %+v, found = %t, err = %v, want the failure with its stack trace", latest, found, err)
	}
	if _, found, err := store.LatestFailure(ctx, chtest.Project, chtest.Environment, "another", at.Add(-time.Hour), at.Add(time.Microsecond)); err != nil || found {
		t.Fatalf("found = %t, err = %v, want nothing for another fingerprint", found, err)
	}
}
