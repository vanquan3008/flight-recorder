package incidents_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestIncidentBatchGroupsOccurrencesAndIsIdempotent(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second).Add(-3 * time.Hour)
	userOne := pgtest.FailingSpan(scope, at, "1111111111111111", "user 1 not found")
	batch := []telemetry.Event{
		userOne,
		pgtest.FailingSpan(scope, at.Add(time.Minute), "2222222222222222", "user 2 not found"),
		userOne, // duplicate delivery inside one batch
		pgtest.FailingSpan(scope, at.Add(2*time.Minute), "3333333333333333", "connection refused"),
		pgtest.FailingSpan(scope, at.Add(2*time.Hour), "4444444444444444", "user 3 not found"), // outside the window
	}
	for attempt := range 2 { // the second attempt models an exporter retry
		if err := database.RecordFailures(ctx, scope, batch); err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
	}

	rows, err := database.Pool.Query(ctx, `
		SELECT error_message, occurrence_count, first_seen_at, last_seen_at
		FROM incidents WHERE project_id = $1 ORDER BY first_seen_at, error_message`, scope.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	type summary struct {
		message     string
		occurrences int64
		first, last time.Time
	}
	var got []summary
	for rows.Next() {
		var row summary
		if err := rows.Scan(&row.message, &row.occurrences, &row.first, &row.last); err != nil {
			t.Fatal(err)
		}
		got = append(got, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []summary{
		{"user 2 not found", 2, at, at.Add(time.Minute)},
		{"connection refused", 1, at.Add(2 * time.Minute), at.Add(2 * time.Minute)},
		{"user 3 not found", 1, at.Add(2 * time.Hour), at.Add(2 * time.Hour)},
	}
	if len(got) != len(want) {
		t.Fatalf("incidents = %+v, want %+v", got, want)
	}
	for index := range want {
		if got[index].message != want[index].message || got[index].occurrences != want[index].occurrences ||
			!got[index].first.Equal(want[index].first) || !got[index].last.Equal(want[index].last) {
			t.Fatalf("incident %d = %+v, want %+v", index, got[index], want[index])
		}
	}

	var occurrences int
	if err := database.Pool.QueryRow(ctx, "SELECT count(*) FROM incident_occurrences WHERE project_id = $1", scope.ProjectID).Scan(&occurrences); err != nil {
		t.Fatal(err)
	}
	if occurrences != 4 {
		t.Fatalf("occurrences = %d, want 4", occurrences)
	}
}

// TestIncidentEventsPageOldestFirst pins the ListIncidentEventLinks cursor contract: events come
// oldest first, and a page resumes strictly after the (occurred_at, event ID) cursor of the
// previous one.
func TestIncidentEventsPageOldestFirst(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second).Add(-3 * time.Hour)
	// One fingerprint inside one window, stored out of order: a single incident with three events.
	batch := []telemetry.Event{
		pgtest.FailingSpan(scope, at.Add(2*time.Minute), "3333333333333333", "user 3 not found"),
		pgtest.FailingSpan(scope, at, "1111111111111111", "user 1 not found"),
		pgtest.FailingSpan(scope, at.Add(time.Minute), "2222222222222222", "user 2 not found"),
	}
	if err := database.RecordFailures(ctx, scope, batch); err != nil {
		t.Fatal(err)
	}
	var incidentID string
	if err := database.Pool.QueryRow(ctx, "SELECT id FROM incidents WHERE project_id = $1", scope.ProjectID).Scan(&incidentID); err != nil {
		t.Fatal(err)
	}

	// A limit of one also returns the lookahead row the handler uses to emit a cursor.
	first, err := database.ListIncidentEventLinks(ctx, scope.ProjectID, scope.EnvironmentID, incidentID, 1, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 2 || !first[0].OccurredAt.Equal(at) || !first[1].OccurredAt.Equal(at.Add(time.Minute)) {
		t.Fatalf("first page = %+v, want the two oldest events", first)
	}
	if first[0].EventID != batch[1].ID || first[0].ServiceName == "" {
		t.Fatalf("first event = %+v, want the link of %s with the incident's fields", first[0], batch[1].ID)
	}

	rest, err := database.ListIncidentEventLinks(ctx, scope.ProjectID, scope.EnvironmentID, incidentID, 10, first[0].OccurredAt, first[0].EventID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rest) != 2 || !rest[0].OccurredAt.Equal(at.Add(time.Minute)) || !rest[1].OccurredAt.Equal(at.Add(2*time.Minute)) {
		t.Fatalf("next page = %+v, want the two events after the cursor", rest)
	}
}
