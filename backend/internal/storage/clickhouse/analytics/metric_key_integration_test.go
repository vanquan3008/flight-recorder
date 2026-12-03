package analytics_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// Reads of a recent window must use the hourly key instead of scanning every hour of the week.
func TestRecentMetricReadsSkipOlderHoursIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	// 100 series, one point a minute for two days: 288,000 rows.
	seed := fmt.Sprintf(`INSERT INTO tracepilot_metric_points (project_id, environment_id, id, series_id, metric_name, metric_type, service_name, occurred_at, value, exemplars)
SELECT toUUID('%s'), toUUID('%s'), generateUUIDv4(), 'series-' || toString(number %% 100), 'metric_' || toString(number %% 5), 'gauge',
    'service-' || toString(number %% 10), toDateTime64('%s', 9, 'UTC') - toIntervalMinute(2880) + toIntervalMinute(intDiv(number, 100)), number %% 7, '[]'
FROM numbers(100 * 2880) SETTINGS max_partitions_per_insert_block = 0`, chtest.Project, chtest.Environment, end.Format(time.DateTime))
	if err := store.Exec(ctx, seed); err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(ctx, "OPTIMIZE TABLE tracepilot_metric_points FINAL"); err != nil {
		t.Fatal(err)
	}
	started := time.Now().UTC().Add(-time.Second)
	scope := config.IngestionConfig{ProjectID: chtest.Project, EnvironmentID: chtest.Environment}
	if _, err := store.DetectMetricEvidence(ctx, scope, end); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListMetricPoints(ctx, chtest.Project, analysis.Filter{EnvironmentID: chtest.Environment, From: end.Add(-time.Hour), To: end, Limit: 200}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := store.SignalQuality(ctx, chtest.Project, analysis.Filter{EnvironmentID: chtest.Environment, From: end.Add(-time.Hour), To: end}); err != nil {
		t.Fatal(err)
	}
	if err := store.Exec(ctx, "SYSTEM FLUSH LOGS"); err != nil {
		t.Fatal(err)
	}
	const total = 100 * 2880
	queries := store.Count(t, fmt.Sprintf("SELECT count() FROM system.query_log WHERE type = 'QueryFinish' AND current_database = currentDatabase() "+
		"AND query LIKE '%%tracepilot_metric_points FINAL%%' AND event_time >= toDateTime('%s')", started.Format(time.DateTime)))
	widest := store.Count(t, fmt.Sprintf("SELECT max(read_rows) FROM system.query_log WHERE type = 'QueryFinish' AND current_database = currentDatabase() "+
		"AND query LIKE '%%tracepilot_metric_points FINAL%%' AND query NOT LIKE '%%tracepilot_spans%%' AND event_time >= toDateTime('%s')", started.Format(time.DateTime)))
	if queries < 3 {
		t.Fatalf("found %d metric reads in the query log", queries)
	}
	// About two hours of the 48 qualify, plus whole granules at the edges.
	if widest > total/5 {
		t.Fatalf("a recent read scanned %d of %d rows", widest, total)
	}
}
