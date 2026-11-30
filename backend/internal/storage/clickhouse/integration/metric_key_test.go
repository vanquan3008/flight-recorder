package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/db"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// A database migrated before the hourly key keeps every metric point through the four steps that
// re-key the table.
func TestReKeyingMetricPointsKeepsEveryPointIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	ddl, err := db.MigrationFiles.ReadFile("clickhouse/migrations/000005_tracepilot_metric_points.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{"DROP TABLE tracepilot_metric_points", string(ddl), "TRUNCATE TABLE tracepilot_schema_migrations"} {
		if err := store.exec(ctx, statement); err != nil {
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
		points = append(points, telemetry.MetricDataPoint{ID: telemetry.DeterministicID(at, "rekey", fmt.Sprint(index)), ProjectID: testProject,
			EnvironmentID: testEnvironment, MetricName: "queue.depth", MetricType: telemetry.MetricTypeGauge, ServiceName: "api",
			OccurredAt: at.Add(time.Duration(index) * time.Second), Value: &value})
	}
	for range 2 { // an exporter retry stored the batch twice
		if err := store.StoreMetrics(ctx, testProject, testEnvironment, points); err != nil {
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
	if key := store.count(t, "SELECT position(sorting_key, 'toStartOfHour(occurred_at)') FROM system.tables WHERE database = currentDatabase() AND name = 'tracepilot_metric_points'"); key == 0 {
		t.Fatal("the metric table kept its old sort key")
	}
	if left := store.count(t, "SELECT count() FROM system.tables WHERE database = currentDatabase() AND name = 'tracepilot_metric_points_previous'"); left != 0 {
		t.Fatal("the previous metric table was left behind")
	}
	read, err := store.ListMetricPoints(ctx, testProject, analysis.Filter{EnvironmentID: testEnvironment, From: at, To: at.Add(time.Minute), Limit: 100})
	if err != nil || len(read) != len(points) {
		t.Fatalf("read %d of %d points after re-keying, %v", len(read), len(points), err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
}

// Reads of a recent window must use the hourly key instead of scanning every hour of the week.
func TestRecentMetricReadsSkipOlderHoursIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	// 100 series, one point a minute for two days: 288,000 rows.
	seed := fmt.Sprintf(`INSERT INTO tracepilot_metric_points (project_id, environment_id, id, series_id, metric_name, metric_type, service_name, occurred_at, value, exemplars)
SELECT toUUID('%s'), toUUID('%s'), generateUUIDv4(), 'series-' || toString(number %% 100), 'metric_' || toString(number %% 5), 'gauge',
    'service-' || toString(number %% 10), toDateTime64('%s', 9, 'UTC') - toIntervalMinute(2880) + toIntervalMinute(intDiv(number, 100)), number %% 7, '[]'
FROM numbers(100 * 2880) SETTINGS max_partitions_per_insert_block = 0`, testProject, testEnvironment, end.Format(time.DateTime))
	if err := store.exec(ctx, seed); err != nil {
		t.Fatal(err)
	}
	if err := store.exec(ctx, "OPTIMIZE TABLE tracepilot_metric_points FINAL"); err != nil {
		t.Fatal(err)
	}
	started := time.Now().UTC().Add(-time.Second)
	scope := config.IngestionConfig{ProjectID: testProject, EnvironmentID: testEnvironment}
	if _, err := store.DetectMetricEvidence(ctx, scope, end); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListMetricPoints(ctx, testProject, analysis.Filter{EnvironmentID: testEnvironment, From: end.Add(-time.Hour), To: end, Limit: 200}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := store.SignalQuality(ctx, testProject, analysis.Filter{EnvironmentID: testEnvironment, From: end.Add(-time.Hour), To: end}); err != nil {
		t.Fatal(err)
	}
	if err := store.exec(ctx, "SYSTEM FLUSH LOGS"); err != nil {
		t.Fatal(err)
	}
	const total = 100 * 2880
	queries := store.count(t, fmt.Sprintf("SELECT count() FROM system.query_log WHERE type = 'QueryFinish' AND current_database = currentDatabase() "+
		"AND query LIKE '%%tracepilot_metric_points FINAL%%' AND event_time >= toDateTime('%s')", started.Format(time.DateTime)))
	widest := store.count(t, fmt.Sprintf("SELECT max(read_rows) FROM system.query_log WHERE type = 'QueryFinish' AND current_database = currentDatabase() "+
		"AND query LIKE '%%tracepilot_metric_points FINAL%%' AND query NOT LIKE '%%tracepilot_spans%%' AND event_time >= toDateTime('%s')", started.Format(time.DateTime)))
	if queries < 3 {
		t.Fatalf("found %d metric reads in the query log", queries)
	}
	// About two hours of the 48 qualify, plus whole granules at the edges.
	if widest > total/5 {
		t.Fatalf("a recent read scanned %d of %d rows", widest, total)
	}
}
