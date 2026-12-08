package incidents_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/incidents"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

type storedIssue struct {
	id, status, firstRelease, lastRelease string
	count                                 int64
	firstSeen, lastSeen                   time.Time
	regressedAt                           *time.Time
}

func onlyIssue(t *testing.T, database *pgtest.Database, scope config.IngestionConfig) storedIssue {
	t.Helper()
	var found storedIssue
	if err := database.Pool.QueryRow(context.Background(), `SELECT id, status, COALESCE(first_release, ''), COALESCE(last_release, ''),
		occurrence_count, first_seen_at, last_seen_at, regressed_at FROM issues WHERE project_id = $1`, scope.ProjectID).Scan(
		&found.id, &found.status, &found.firstRelease, &found.lastRelease, &found.count, &found.firstSeen, &found.lastSeen, &found.regressedAt,
	); err != nil {
		t.Fatalf("want exactly one issue: %v", err)
	}
	return found
}

func failingRelease(scope config.IngestionConfig, at time.Time, spanID, release string) telemetry.Event {
	event := pgtest.FailingSpan(scope, at, spanID, "payment declined")
	event.ServiceVersion = release
	return event
}

func TestIssueSpansTheIncidentsOfOneFailureIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	start := time.Now().UTC().Truncate(time.Second).Add(-6 * time.Hour)
	// Hours apart, so each burst opens its own incident.
	batches := [][]telemetry.Event{
		{failingRelease(scope, start.Add(3*time.Hour), "3333333333333333", "")},
		{failingRelease(scope, start, "1111111111111111", "1.0.0"), failingRelease(scope, start.Add(time.Minute), "2222222222222222", "1.1.0")},
		{failingRelease(scope, start.Add(5*time.Hour), "4444444444444444", "1.2.0")},
	}
	for _, batch := range batches {
		for range 2 { // the second attempt models an exporter retry
			if err := database.RecordFailures(ctx, scope, batch); err != nil {
				t.Fatal(err)
			}
		}
	}
	found := onlyIssue(t, database, scope)
	if found.count != 4 || found.status != "UNRESOLVED" || !found.firstSeen.Equal(start) || !found.lastSeen.Equal(start.Add(5*time.Hour)) {
		t.Fatalf("issue = %+v, want 4 unresolved occurrences across the whole range", found)
	}
	if found.firstRelease != "1.0.0" || found.lastRelease != "1.2.0" {
		t.Fatalf("releases = %s..%s, want 1.0.0..1.2.0", found.firstRelease, found.lastRelease)
	}
	incidentCount := pgtest.CountRows(t, database, "SELECT count(*) FROM incidents WHERE project_id = $1", scope.ProjectID)
	linked := pgtest.CountRows(t, database, "SELECT count(*) FROM incidents WHERE project_id = $1 AND issue_id = $2", scope.ProjectID, found.id)
	if incidentCount != 3 || linked != incidentCount {
		t.Fatalf("%d of %d incidents point at the issue, want 3 of 3", linked, incidentCount)
	}
}

func TestResolvedIssueRegressesOnlyForANewerFailureIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	failedAt := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	if err := database.RecordFailures(ctx, scope, []telemetry.Event{failingRelease(scope, failedAt, "1111111111111111", "1.0.0")}); err != nil {
		t.Fatal(err)
	}
	resolvedAt := failedAt.Add(30 * time.Minute)
	setIssueStatus(t, database, scope, "RESOLVED", &resolvedAt)

	// A late event from before the fix leaves the issue resolved.
	if err := database.RecordFailures(ctx, scope, []telemetry.Event{failingRelease(scope, failedAt.Add(time.Minute), "2222222222222222", "1.0.0")}); err != nil {
		t.Fatal(err)
	}
	if found := onlyIssue(t, database, scope); found.status != "RESOLVED" || found.regressedAt != nil {
		t.Fatalf("issue = %+v, want it still resolved", found)
	}
	if err := database.RecordFailures(ctx, scope, []telemetry.Event{failingRelease(scope, resolvedAt.Add(time.Minute), "3333333333333333", "1.1.0")}); err != nil {
		t.Fatal(err)
	}
	if found := onlyIssue(t, database, scope); found.status != "REGRESSED" || found.regressedAt == nil || found.lastRelease != "1.1.0" {
		t.Fatalf("issue = %+v, want it regressed in 1.1.0", found)
	}

	setIssueStatus(t, database, scope, "IGNORED", nil)
	if err := database.RecordFailures(ctx, scope, []telemetry.Event{failingRelease(scope, resolvedAt.Add(2*time.Minute), "4444444444444444", "1.1.0")}); err != nil {
		t.Fatal(err)
	}
	if found := onlyIssue(t, database, scope); found.status != "IGNORED" || found.count != 4 {
		t.Fatalf("issue = %+v, want it still ignored and counting", found)
	}
}

func TestDetectorIncidentHasNoIssueIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	at := time.Now().UTC().Truncate(time.Second)
	detection := telemetry.Event{
		ID: telemetry.DeterministicID(at, "issue-detector", scope.ProjectID), ProjectID: scope.ProjectID, Environment: scope.EnvironmentName,
		ServiceName: "api", Type: telemetry.EventCustom, Timestamp: at, Severity: "ERROR", Status: "ERROR",
		ErrorType: "OBSERVABILITY_ANOMALY", ErrorMessage: "error rate rose", Attributes: map[string]any{"detector": "baseline"},
	}
	if err := pgx.BeginFunc(ctx, database.Pool, func(transaction pgx.Tx) error {
		_, _, _, err := incidents.RecordOccurrence(ctx, transaction, scope, detection)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if issues := pgtest.CountRows(t, database, "SELECT count(*) FROM issues WHERE project_id = $1", scope.ProjectID); issues != 0 {
		t.Fatalf("issues = %d, want none for a detector summary", issues)
	}
	if unlinked := pgtest.CountRows(t, database, "SELECT count(*) FROM incidents WHERE project_id = $1 AND issue_id IS NULL", scope.ProjectID); unlinked != 1 {
		t.Fatalf("unlinked incidents = %d, want the detector's incident without an issue", unlinked)
	}
}

func setIssueStatus(t *testing.T, database *pgtest.Database, scope config.IngestionConfig, status string, resolvedAt *time.Time) {
	t.Helper()
	if _, err := database.Pool.Exec(context.Background(), "UPDATE issues SET status = $2, resolved_at = $3 WHERE project_id = $1",
		scope.ProjectID, status, resolvedAt); err != nil {
		t.Fatal(err)
	}
}
