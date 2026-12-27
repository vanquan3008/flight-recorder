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

type telemetryTable struct {
	name, column string
	partition    config.LogPartition
}

func (store *Retention) telemetryTables() []telemetryTable {
	return []telemetryTable{
		{"tracepilot_log_records", "occurred_at", store.client.Config().LogPartition},
		{"tracepilot_spans", "started_at", config.LogPartitionWeekly},
		{"tracepilot_failure_events", "occurred_at", config.LogPartitionWeekly},
		{"tracepilot_trace_index", "started_at", config.LogPartitionWeekly},
		{"tracepilot_metric_points", "occurred_at", config.LogPartitionWeekly},
		{"tracepilot_span_minutes", "minute", config.LogPartitionWeekly},
		{"tracepilot_span_minute_marks", "minute", config.LogPartitionWeekly},
		{"tracepilot_span_minute_done", "minute", config.LogPartitionWeekly},
	}
}

// pendingDeleteSQL finds an unfinished mutation on one table whose command names
// the project. A mutation keeps its WHERE clause with the parameters substituted,
// so the project ID appears in its command as a literal.
const pendingDeleteSQL = `SELECT 1 FROM system.mutations
WHERE database = {database:String} AND table = {table:String} AND NOT is_done
  AND position(command, {project:String}) > 0
LIMIT 1`

// backgroundDelete submits a lightweight DELETE without waiting for its mutation.
var backgroundDelete = client.Settings{"lightweight_deletes_sync": 0}

// ExpireProjectTelemetry submits, for each telemetry table that holds the
// project's rows from before the cutoff, rounded down to an hour, a lightweight DELETE that runs
// in the background.
//
// A DELETE waits for its mutation by default, and marking rows across a large
// table can outlast the request timeout. The client would then report a failure
// while the server kept working, and the tables after it would wait for the next
// sweep. Submitting the mutation without waiting keeps the sweep within its
// deadline. Reads already apply the project's cutoff, so no expired row becomes
// visible while a mutation runs. A table that still has an unfinished delete for
// the project is skipped, so a slow mutation never gets a duplicate behind it.
func (store *Retention) ExpireProjectTelemetry(ctx context.Context, projectID string, before time.Time) error {
	if !telemetry.ValidUUID(projectID) || before.IsZero() {
		return errors.New("invalid ClickHouse retention scope")
	}
	cutoff := before.UTC().Truncate(time.Hour)
	if !cutoff.After(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
		return nil // DateTime64 cannot represent any earlier row.
	}
	for _, table := range store.telemetryTables() {
		// 1. Leave the table alone while an earlier delete for the project still runs there.
		pending, err := store.exists(ctx, pendingDeleteSQL, map[string]string{
			"database": store.client.Config().Database, "table": table.name, "project": projectID,
		})
		if err != nil {
			return err
		}
		if pending {
			continue
		}

		// 2. Look for expired rows; most sweeps find none and submit nothing.
		params := map[string]string{"project": projectID}
		terms := client.AddTime([]string{"project_id = {project:UUID}"}, params, table.column, "before", "<", cutoff)
		if table.name == "tracepilot_metric_points" {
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

		// 3. Submit the mutation and move on without waiting for it.
		if err := store.client.ExecWith(ctx, "DELETE FROM "+table.name+" WHERE "+predicate, params, backgroundDelete); err != nil {
			return err
		}
	}
	return nil
}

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

// DropPartitionsBefore drops partitions whose range ends at or before cutoff.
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

func digits(id string) bool { return id != "" && strings.Trim(id, "0123456789") == "" }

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
	if len(id) != len(layout) || !digits(id) {
		return time.Time{}, false
	}
	start, err := time.ParseInLocation(layout, id, time.UTC)
	if err != nil {
		return time.Time{}, false
	}
	return start.AddDate(years, months, days), true
}
