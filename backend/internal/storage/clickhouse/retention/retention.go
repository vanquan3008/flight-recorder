package retention

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// telemetryTable is a table retention expires; the span rollups expire with the spans they summarize.
type telemetryTable struct {
	name, column string
	partition    config.LogPartition
}

func (store *Retention) telemetryTables() []telemetryTable {
	return []telemetryTable{
		{"tracepilot_log_records", "occurred_at", store.client.Config().LogPartition},
		{"tracepilot_spans", "started_at", config.LogPartitionWeekly},
		{"tracepilot_trace_index", "started_at", config.LogPartitionWeekly},
		{"tracepilot_metric_points", "occurred_at", config.LogPartitionWeekly},
		{"tracepilot_span_minutes", "minute", config.LogPartitionWeekly},
		{"tracepilot_span_minute_marks", "minute", config.LogPartitionWeekly},
		{"tracepilot_span_minute_done", "minute", config.LogPartitionWeekly},
	}
}

// ExpireProjectTelemetry removes one project's rows before the start of the
// cutoff's UTC day with lightweight deletes, which mark rows instead of
// rewriting parts. Partitions every project has expired go through
// DropPartitionsBefore instead.
func (store *Retention) ExpireProjectTelemetry(ctx context.Context, projectID string, before time.Time) error {
	if !telemetry.ValidUUID(projectID) || before.IsZero() {
		return errors.New("invalid ClickHouse retention scope")
	}
	cutoff := before.UTC().Truncate(24 * time.Hour)
	if !cutoff.After(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
		return nil // DateTime64 cannot represent any earlier row.
	}
	for _, table := range store.telemetryTables() {
		params := map[string]string{"project": projectID}
		terms := client.AddTime([]string{"project_id = {project:UUID}"}, params, table.column, "before", "<", cutoff)
		if table.name == "tracepilot_metric_points" {
			// The cutoff is a UTC midnight, so every hour before it is wholly expired.
			terms = append(terms, "toStartOfHour(occurred_at) < {before:DateTime64(9, 'UTC')}")
		}
		predicate := strings.Join(terms, " AND ")
		expired, err := store.exists(ctx, "SELECT 1 FROM "+table.name+" WHERE "+predicate+" LIMIT 1", params)
		if err != nil {
			return err
		}
		if !expired {
			continue
		}
		if err := store.client.Exec(ctx, "DELETE FROM "+table.name+" WHERE "+predicate, params); err != nil {
			return err
		}
	}
	return nil
}

// exists reports whether the statement returns a row.
func (store *Retention) exists(ctx context.Context, statement string, parameters map[string]string) (bool, error) {
	rows, err := store.client.Query(ctx, statement, parameters, nil)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	found := rows.Next()
	return found, rows.Err()
}

type partitionRow struct {
	ID string `ch:"partition_id"`
}

// DropPartitionsBefore drops every partition whose time range ends at or before
// the cutoff, which callers derive from the longest project policy.
func (store *Retention) DropPartitionsBefore(ctx context.Context, before time.Time) error {
	for _, table := range store.telemetryTables() {
		parts, err := client.QueryRows[partitionRow](ctx, store.client, "SELECT DISTINCT partition_id FROM system.parts WHERE database = {database:String} AND table = {table:String} AND active",
			map[string]string{"database": store.client.Config().Database, "table": table.name})
		if err != nil {
			return err
		}
		for _, part := range parts {
			if end, known := partitionEnd(table.partition, part.ID); !known || end.After(before) {
				continue
			}
			if err := store.client.Exec(ctx, "ALTER TABLE "+table.name+" DROP PARTITION ID '"+part.ID+"'", nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// partitionEnd reads the end of a partition's time range from its ID: YYYYMMDD
// for a day or a week's Monday, YYYYMM for a month and YYYY for a year. Only
// digit IDs are accepted, so an ID is safe to place in DROP PARTITION.
func partitionEnd(granularity config.LogPartition, id string) (time.Time, bool) {
	layout, days, months, years := "20060102", 7, 0, 0
	switch granularity {
	case config.LogPartitionDaily:
		days = 1
	case config.LogPartitionMonthly:
		layout, days, months = "200601", 0, 1
	case config.LogPartitionYearly:
		layout, days, years = "2006", 0, 1
	}
	if len(id) != len(layout) || strings.Trim(id, "0123456789") != "" {
		return time.Time{}, false
	}
	start, err := time.ParseInLocation(layout, id, time.UTC)
	if err != nil {
		return time.Time{}, false
	}
	return start.AddDate(years, months, days), true
}
