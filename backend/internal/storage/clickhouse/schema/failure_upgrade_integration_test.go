package schema_test

import (
	"context"
	"testing"

	"github.com/vanquan3008/tracepilot/db"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestUpgradeFailureHistoryFromVersion14Integration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	ddl, err := db.MigrationFiles.ReadFile("clickhouse/migrations/000014_tracepilot_failure_events.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"DROP TABLE tracepilot_failure_events", string(ddl),
		"TRUNCATE TABLE tracepilot_schema_migrations",
		"INSERT INTO tracepilot_failure_events (event_id, occurred_at, service_name) VALUES ('00000000-0000-0000-0000-000000000001', now(), 'legacy')",
	} {
		if err := store.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := recordMigration(ctx, store, 14); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		if n := store.Count(t, "SELECT count() FROM tracepilot_failure_events WHERE service_name='legacy' AND fingerprint='' AND stacktrace=''"); n != 1 {
			t.Fatalf("legacy failures = %d, want 1", n)
		}
	}
}
