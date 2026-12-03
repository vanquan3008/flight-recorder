package schema

import (
	"context"
	"fmt"
	"strings"

	"github.com/vanquan3008/tracepilot/db"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/migrations"
)

func (store *Schema) MigrationStatus(ctx context.Context) (migrations.Status, error) {
	list, err := db.ListMigrations(db.ClickHouseMigrations)
	if err != nil {
		return migrations.Status{}, err
	}
	return store.migrationStatus(ctx, list)
}

type tableName struct {
	Name string `ch:"name"`
}

type journalRow struct {
	Version uint64 `ch:"version"`
	Dirty   bool   `ch:"dirty"`
}

func (store *Schema) migrationStatus(ctx context.Context, history []db.Migration) (migrations.Status, error) {
	state := migrations.NewStatus(history, 0, false)
	tables, err := client.QueryRows[tableName](ctx, store.client, `SELECT name FROM system.tables
WHERE database = {database:String} AND name = 'tracepilot_schema_migrations'`,
		map[string]string{"database": store.client.Config().Database})
	// A database that does not exist yet has no migrations. Reading status must not create it.
	if client.IsUnknownDatabase(err) {
		return state, nil
	}
	if err != nil || len(tables) == 0 {
		return state, err
	}
	journal, err := client.QueryRows[journalRow](ctx, store.client, `
	SELECT version, CAST(countIf(dirty = false) = 0 AS Bool) AS dirty
	FROM tracepilot_schema_migrations
	GROUP BY version ORDER BY version DESC LIMIT 1`, nil)
	if err != nil {
		return state, fmt.Errorf("read ClickHouse migration status: %w", err)
	}
	if len(journal) == 0 {
		return state, nil
	}
	return migrations.NewStatus(history, uint(journal[0].Version), journal[0].Dirty), nil
}

// Migrate manages ClickHouse independently of PostgreSQL.
// shortcut: ClickHouse has no migration lock; use one updater for non-idempotent DDL.
func (store *Schema) Migrate(ctx context.Context) error {
	list, err := db.ListMigrations(db.ClickHouseMigrations)
	if err != nil {
		return err
	}
	if err := store.client.OnServer(ctx, func(ctx context.Context, server *client.Client) error {
		return server.Exec(ctx, "CREATE DATABASE IF NOT EXISTS `"+store.client.Config().Database+"`", nil)
	}); err != nil {
		return err
	}
	state, err := store.migrationStatus(ctx, list)
	if err != nil {
		return err
	}
	if state.Dirty || state.Version > state.Target {
		return fmt.Errorf("ClickHouse migration requires repair or a newer binary: version: %d, target: %d, dirty: %t, pending: %v",
			state.Version, state.Target, state.Dirty, state.Pending)
	}
	if err := store.client.Exec(ctx, `CREATE TABLE IF NOT EXISTS tracepilot_schema_migrations (
version UInt64, dirty Bool) ENGINE = MergeTree ORDER BY (version, dirty)`, nil); err != nil {
		return err
	}
	for _, migration := range list {
		if migration.Version <= state.Version {
			continue
		}
		data, err := db.MigrationFiles.ReadFile(migration.FilePath)
		if err != nil {
			return err
		}
		if err := store.recordMigration(ctx, migration.Version, true); err != nil {
			return err
		}
		if err := store.applyMigration(ctx, string(data)); err != nil {
			return fmt.Errorf("ClickHouse migration %d: %w", migration.Version, err)
		}
		if err := store.recordMigration(ctx, migration.Version, false); err != nil {
			return err
		}
	}
	if len(state.Pending) == 0 {
		return store.readySchema(ctx)
	}
	return nil
}

func (store *Schema) recordMigration(ctx context.Context, version uint, dirty bool) error {
	return store.client.Exec(ctx, fmt.Sprintf("INSERT INTO tracepilot_schema_migrations VALUES (%d, %t)", version, dirty), nil)
}

func (store *Schema) applyMigration(ctx context.Context, ddl string) error {
	ddl = strings.ReplaceAll(ddl, "__PARTITION__", store.client.Config().LogPartition.PartitionExpr())
	return store.client.ExecSchema(ctx, ddl)
}
