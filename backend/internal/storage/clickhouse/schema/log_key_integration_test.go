package schema_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/db"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// A database that ordered logs by service keeps every log, unchanged, through the steps that re-key
// the table by time. The upgrade may choose another partition size for the new table.
func TestReKeyingLogsKeepsEveryLogIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	ddl, err := db.MigrationFiles.ReadFile("clickhouse/migrations/000001_tracepilot_log_records.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{"DROP TABLE tracepilot_log_records", "TRUNCATE TABLE tracepilot_schema_migrations"} {
		if err := store.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := applyMigration(ctx, store, string(ddl)); err != nil {
		t.Fatal(err)
	}
	if err := recordMigration(ctx, store, 15); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Add(-20 * 24 * time.Hour) // Spans several weekly partitions.
	var events []telemetry.Event
	for index := range 50 {
		event := chtest.Log(at.Add(time.Duration(index)*9*time.Hour), fmt.Sprint("rekey-", index))
		event.ServiceName = fmt.Sprint("service-", index%3)
		events = append(events, event)
	}
	for range 2 { // An exporter retry stored the batch twice.
		if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, events); err != nil {
			t.Fatal(err)
		}
	}
	const checksum = "SELECT toInt64(sum(cityHash64(*)) % 1000000007) FROM (SELECT DISTINCT * FROM tracepilot_log_records)"
	before := store.Count(t, checksum)

	daily := openWithPartition(t, store.Raw.Config().Database, config.LogPartitionDaily)
	if err := daily.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if after := store.Count(t, checksum); after != before {
		t.Fatal("re-keying changed the stored logs")
	}
	if key := store.Count(t, "SELECT sorting_key = 'project_id, environment_id, occurred_at, event_id' FROM system.tables WHERE database = currentDatabase() AND name = 'tracepilot_log_records'"); key != 1 {
		t.Fatal("the log table kept its old sort key")
	}
	if left := store.Count(t, "SELECT count() FROM system.tables WHERE database = currentDatabase() AND name = 'tracepilot_log_records_previous'"); left != 0 {
		t.Fatal("the previous log table was left behind")
	}
	read, more, err := store.ListLogs(ctx, chtest.Project, query.LogFilter{EnvironmentID: chtest.Environment, Limit: 100})
	if err != nil || more || len(read) != len(events) {
		t.Fatalf("read %d of %d logs after re-keying, more=%t, %v", len(read), len(events), more, err)
	}
	for index, record := range read {
		if want := events[len(events)-1-index]; record.EventID != want.ID || !strings.HasPrefix(record.ServiceName, "service-") {
			t.Fatalf("log %d = %+v, want %s", index, record, want.ID)
		}
	}
	if err := daily.Ready(ctx); err != nil {
		t.Fatal(err)
	}
}
