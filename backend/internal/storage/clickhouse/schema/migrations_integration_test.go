package schema_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/db"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestClickHouseRerunAfterLostJournalKeepsLogsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	event := chtest.Log(time.Now().UTC(), "rerun-migration")
	if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, []telemetry.Event{event}); err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(ctx, "DROP TABLE tracepilot_schema_migrations"); err != nil {
		t.Fatal(err)
	}
	state, err := store.MigrationStatus(ctx)
	if err != nil || state.Version != 0 || len(state.Pending) != int(state.Target) {
		t.Fatalf("status without a journal: %+v, %v", state, err)
	}
	if err := store.Ready(ctx); err == nil {
		t.Fatal("an unversioned schema passed readiness")
	}
	for range 2 {
		if err := store.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	row, err := store.GetLog(ctx, chtest.Project, chtest.Environment, event.ID)
	if err != nil || row.EventID != event.ID {
		t.Fatalf("rerunning migrations lost a log: %+v, %v", row, err)
	}
	state, err = store.MigrationStatus(ctx)
	if err != nil || state.Version != state.Target || state.Dirty || len(state.Pending) != 0 {
		t.Fatalf("migrated status: %+v, %v", state, err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestClickHouseRefusesNewerSchemaIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	state, err := store.MigrationStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := recordMigration(ctx, store, state.Target+1); err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx); err == nil {
		t.Fatal("older binary accepted a newer ClickHouse schema")
	}
	if err := store.Ready(ctx); err == nil {
		t.Fatal("newer ClickHouse schema passed readiness")
	}
}

func TestClickHouseReadinessRequiresMaterializedViewsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	for _, view := range []struct{ name, migration string }{
		{"tracepilot_trace_index_mv", "000004_tracepilot_trace_index_view.up.sql"},
		{"tracepilot_span_minute_marks_mv", "000008_tracepilot_span_minute_marks_view.up.sql"},
	} {
		if err := store.Exec(ctx, "DROP VIEW "+view.name); err != nil {
			t.Fatal(err)
		}
		if err := store.Ready(ctx); err == nil || !strings.Contains(err.Error(), view.name) {
			t.Fatalf("readiness without %s: %v", view.name, err)
		}
		ddl, err := db.MigrationFiles.ReadFile("clickhouse/migrations/" + view.migration)
		if err != nil {
			t.Fatal(err)
		}
		if err := applyMigration(ctx, store, string(ddl)); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	span := chtest.Span(time.Now().UTC(), "after-view-repair")
	chtest.StoreSpans(t, store, span)
	spans, _, err := store.GetTrace(ctx, chtest.Project, chtest.Environment, span.TraceID, query.SpanPage{Limit: 1})
	if err != nil || len(spans) != 1 || spans[0].EventID != span.ID {
		t.Fatalf("trace detail after view repair: %+v, %v", spans, err)
	}
}

// recordMigration marks a version as applied without running it.
func recordMigration(ctx context.Context, store *chtest.Fixture, version uint) error {
	return store.Exec(ctx, fmt.Sprintf("INSERT INTO tracepilot_schema_migrations VALUES (%d, false)", version))
}

// applyMigration runs a migration's DDL as Migrate does.
func applyMigration(ctx context.Context, store *chtest.Fixture, ddl string) error {
	ddl = strings.ReplaceAll(ddl, "__PARTITION__", store.Raw.Config().LogPartition.PartitionExpr())
	return store.Exec(ctx, ddl)
}
