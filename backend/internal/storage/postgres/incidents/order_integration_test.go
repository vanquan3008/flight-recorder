package incidents_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestLateOccurrenceKeepsNewerIncidentDetails(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	newer := pgtest.FailingSpan(scope, at, "1111111111111111", "user 2 not found")
	newer.TraceID, newer.RequestID, newer.Severity = "22222222222222222222222222222222", "request-2", "FATAL"
	older := pgtest.FailingSpan(scope, at.Add(-time.Minute), "2222222222222222", "user 1 not found")
	older.RequestID = "request-1"
	for _, event := range []telemetry.Event{newer, older} {
		if err := database.RecordFailures(ctx, scope, []telemetry.Event{event}); err != nil {
			t.Fatal(err)
		}
	}
	var id string
	if err := database.Pool.QueryRow(ctx, "SELECT id FROM incidents WHERE project_id = $1", scope.ProjectID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	got, err := database.GetIncident(ctx, scope.ProjectID, scope.EnvironmentID, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.TraceID != newer.TraceID || got.RequestID != newer.RequestID || got.ErrorMessage != newer.ErrorMessage || got.Severity != "CRITICAL" {
		t.Fatalf("late occurrence replaced newer incident details: %+v", got)
	}
	if got.OccurrenceCount != 2 || !got.FirstSeenAt.Equal(older.Timestamp) || !got.LastSeenAt.Equal(newer.Timestamp) {
		t.Fatalf("late occurrence did not extend the incident history: %+v", got)
	}
	// A later event still replaces the details, retaining optional values it omits.
	latest := pgtest.FailingSpan(scope, at.Add(time.Minute), "3333333333333333", "user 3 not found")
	latest.TraceID = ""
	stale := pgtest.FailingSpan(scope, at.Add(-30*time.Second), "4444444444444444", "user 4 not found")
	stale.TraceID, stale.RequestID = older.TraceID, older.RequestID
	if err := database.RecordFailures(ctx, scope, []telemetry.Event{latest, stale}); err != nil {
		t.Fatal(err)
	}
	got, err = database.GetIncident(ctx, scope.ProjectID, scope.EnvironmentID, id)
	if err != nil || got.OccurrenceCount != 4 || got.TraceID != newer.TraceID || got.RequestID != newer.RequestID || got.ErrorMessage != latest.ErrorMessage || got.Severity != "ERROR" {
		t.Fatalf("newer occurrence details = %+v, err = %v", got, err)
	}
}
