package retention_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// A policy with odd hours deletes the finished hours before its cutoff, not only whole days.
func TestShortRetentionDeletesByTheHour(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	cutoff := time.Now().UTC().Add(-6 * time.Hour).Truncate(time.Hour)
	expired, kept := chtest.Log(cutoff.Add(-time.Nanosecond), "expired"), chtest.Log(cutoff, "kept")
	if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, []telemetry.Event{expired, kept}); err != nil {
		t.Fatal(err)
	}
	if err := store.ExpireProjectTelemetry(ctx, chtest.Project, cutoff.Add(59*time.Minute)); err != nil {
		t.Fatal(err)
	}
	store.WaitForMutations(t)
	rows, _, err := store.ListLogs(ctx, chtest.Project, query.LogFilter{EnvironmentID: chtest.Environment, Limit: 10})
	if err != nil || len(rows) != 1 || rows[0].EventID != kept.ID {
		t.Fatalf("logs left = %+v, %v; want only the one from the cutoff's hour", rows, err)
	}
}

func TestProjectLogRetentionDeletesOnlyExpiredLogsInThatProject(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	now := time.Now().UTC()
	old, recent := chtest.Log(now.Add(-48*time.Hour), "expired"), chtest.Log(now, "recent")
	if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, []telemetry.Event{old, recent}); err != nil {
		t.Fatal(err)
	}
	other := chtest.Log(old.Timestamp, "other-expired")
	other.ProjectID = "01900000-0000-7000-8000-000000000003"
	if err := store.StoreLogs(ctx, other.ProjectID, chtest.Environment, []telemetry.Event{other}); err != nil {
		t.Fatal(err)
	}
	// The second sweep must not queue a duplicate: the first delete is either still running, which
	// the pending check sees in system.mutations, or finished, so no expired row is left.
	for range 2 {
		if err := store.ExpireProjectTelemetry(ctx, chtest.Project, now.Add(-24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	store.WaitForMutations(t)
	if deletes := store.Count(t, "SELECT count() FROM system.mutations WHERE database = currentDatabase() "+
		"AND table = 'tracepilot_log_records' AND position(command, '"+chtest.Project+"') > 0"); deletes != 1 {
		t.Fatalf("log deletes for the project = %d, want 1 named by its project ID", deletes)
	}
	rows, _, err := store.ListLogs(ctx, chtest.Project, query.LogFilter{EnvironmentID: chtest.Environment, Limit: 10})
	if err != nil || len(rows) != 1 || rows[0].EventID != recent.ID {
		t.Fatalf("expired log remains visible: %+v, %v", rows, err)
	}
	if row, err := store.GetLog(ctx, chtest.Project, chtest.Environment, old.ID); err != nil || row.EventID != "" {
		t.Fatalf("expired detail remains visible: %+v, %v", row, err)
	}
	if row, err := store.GetLog(ctx, other.ProjectID, chtest.Environment, other.ID); err != nil || row.EventID != other.ID {
		t.Fatalf("cleanup affected another project: %+v, %v", row, err)
	}
}
