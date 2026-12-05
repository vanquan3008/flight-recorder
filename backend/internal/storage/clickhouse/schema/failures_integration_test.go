package schema_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestDirtyMigrationBlocksMigrateAndReadyIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	state, err := store.MigrationStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(ctx, "TRUNCATE TABLE tracepilot_schema_migrations"); err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(ctx, fmt.Sprintf("INSERT INTO tracepilot_schema_migrations VALUES (%d, true)", state.Target)); err != nil {
		t.Fatal(err)
	}
	dirty, err := store.MigrationStatus(ctx)
	if err != nil || !dirty.Dirty || dirty.Version != state.Target {
		t.Fatalf("status = %+v, %v", dirty, err)
	}
	if err := store.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "repair") {
		t.Fatalf("migrate over a dirty journal = %v", err)
	}
	if err := store.Ready(ctx); err == nil {
		t.Fatal("a dirty schema passed readiness")
	}
}
