package schema_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/db"
	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// A database migrated before the hourly key keeps every metric point through the four steps that
// re-key the table.
func TestReKeyingMetricPointsKeepsEveryPointIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	ddl, err := db.MigrationFiles.ReadFile("clickhouse/migrations/000005_tracepilot_metric_points.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{"DROP TABLE tracepilot_metric_points", string(ddl), "TRUNCATE TABLE tracepilot_schema_migrations"} {
		if err := store.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if err := recordMigration(ctx, store, 9); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Minute).Add(-30 * time.Minute)
	var points []telemetry.MetricDataPoint
	for index := range 50 {
		value := float64(index)
		points = append(points, telemetry.MetricDataPoint{ID: telemetry.DeterministicID(at, "rekey", fmt.Sprint(index)), ProjectID: chtest.Project,
			EnvironmentID: chtest.Environment, MetricName: "queue.depth", MetricType: telemetry.MetricTypeGauge, ServiceName: "api",
			OccurredAt: at.Add(time.Duration(index) * time.Second), Value: &value})
	}
	for range 2 { // an exporter retry stored the batch twice
		if err := store.StoreMetrics(ctx, chtest.Project, chtest.Environment, points); err != nil {
			t.Fatal(err)
		}
	}

	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	state, err := store.MigrationStatus(ctx)
	if err != nil || state.Version != state.Target || state.Dirty {
		t.Fatalf("status after re-keying = %+v, %v", state, err)
	}
	if key := store.Count(t, "SELECT position(sorting_key, 'toStartOfHour(occurred_at)') FROM system.tables WHERE database = currentDatabase() AND name = 'tracepilot_metric_points'"); key == 0 {
		t.Fatal("the metric table kept its old sort key")
	}
	if left := store.Count(t, "SELECT count() FROM system.tables WHERE database = currentDatabase() AND name = 'tracepilot_metric_points_previous'"); left != 0 {
		t.Fatal("the previous metric table was left behind")
	}
	read, err := store.ListMetricPoints(ctx, chtest.Project, analysis.Filter{EnvironmentID: chtest.Environment, From: at, To: at.Add(time.Minute), Limit: 100})
	if err != nil || len(read) != len(points) {
		t.Fatalf("read %d of %d points after re-keying, %v", len(read), len(points), err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
}
