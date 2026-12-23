package logs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

func (store *Logs) StoreLogs(ctx context.Context, projectID, environmentID string, events []telemetry.Event) error {
	rows := make([]storedLog, 0, len(events))
	for _, event := range events {
		if event.ProjectID != projectID || event.EnvironmentID != environmentID || event.Signal != telemetry.SignalLog {
			return fmt.Errorf("ClickHouse log ingestion scope mismatch: %w", telemetry.ErrInvalidEvent)
		}
		row, err := eventLog(event)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	return store.insertLogs(ctx, projectID, environmentID, rows)
}

func (store *Logs) insertLogs(ctx context.Context, projectID, environmentID string, rows []storedLog) error {
	if err := client.ValidateScope(projectID, environmentID); err != nil {
		return err
	}
	for _, row := range rows {
		if !telemetry.ValidUUID(row.EventID) || row.OccurredAt.IsZero() {
			return fmt.Errorf("invalid log identity or timestamp: %w", telemetry.ErrInvalidEvent)
		}
	}
	return client.Insert(ctx, store.client, "tracepilot_log_records", rows)
}

// ListLogs reads matching keys first, then only their full records. Pages stop
// at either the row or byte budget; more is independent of the returned count.
func (store *Logs) ListLogs(ctx context.Context, projectID string, filter query.LogFilter) ([]query.LogRecord, bool, error) {
	if filter.Limit < 1 || filter.Limit > 1000 {
		return nil, false, errors.New("log limit must be between 1 and 1000")
	}
	keys, err := store.pageKeys(ctx, projectID, filter, filter.Limit+1)
	if err != nil {
		return nil, false, err
	}
	if len(keys) == 0 {
		return []query.LogRecord{}, false, nil
	}
	more := len(keys) > filter.Limit
	keys = keys[:min(len(keys), filter.Limit)]
	where, parameters, err := client.Scope(projectID, filter.EnvironmentID)
	if err != nil {
		return nil, false, err
	}
	where = append(where, inKeys(keys, parameters))
	rows, err := store.client.Query(ctx, fmt.Sprintf(listLogsSQL, Columns, strings.Join(where, " AND ")), parameters,
		client.Settings{"max_block_size": pageBlockRows, "preferred_block_size_bytes": 1 << 20})
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	records, cut, err := readLogPage(rows)
	return records, more || cut, err
}

func (store *Logs) GetLog(ctx context.Context, projectID, environmentID, eventID string) (query.LogRecord, error) {
	return store.GetLogSince(ctx, projectID, environmentID, eventID, time.Time{})
}

// GetLogSince returns an empty record and a nil error when the log is missing.
func (store *Logs) GetLogSince(ctx context.Context, projectID, environmentID, eventID string, since time.Time) (query.LogRecord, error) {
	if !telemetry.ValidUUID(eventID) {
		return query.LogRecord{}, errors.New("invalid log ID")
	}
	where, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return query.LogRecord{}, err
	}
	where = append(where, "event_id = {event:UUID}")
	parameters["event"] = eventID
	where = client.AddTime(where, parameters, "occurred_at", "retention_cutoff", ">=", since)
	rows, err := store.readLogs(ctx, fmt.Sprintf(getLogSQL, Columns, strings.Join(where, " AND ")), parameters)
	if err != nil || len(rows) == 0 {
		return query.LogRecord{}, err
	}
	return rows[0], nil
}

func (store *Logs) readLogs(ctx context.Context, sql string, parameters map[string]string) ([]query.LogRecord, error) {
	rows, err := client.QueryRows[storedLog](ctx, store.client, sql, parameters)
	if err != nil {
		return nil, err
	}
	records := make([]query.LogRecord, 0, len(rows))
	for _, row := range rows {
		record, err := row.record()
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

type logCounts struct {
	Logs         int64 `ch:"logs"`
	Uncorrelated int64 `ch:"uncorrelated"`
}

func (store *Logs) LogQuality(ctx context.Context, projectID, environmentID, service string, from, to time.Time) (logs, uncorrelated int64, err error) {
	where, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return 0, 0, err
	}
	where = client.AddTime(where, parameters, "occurred_at", "from", ">=", from)
	where = client.AddTime(where, parameters, "occurred_at", "to", "<=", to)
	where = client.AddEquals(where, parameters, [3]string{"service_name", "service", service})
	rows, err := client.QueryRows[logCounts](ctx, store.client, fmt.Sprintf(logQualitySQL, strings.Join(where, " AND ")), parameters)
	if err != nil {
		return 0, 0, err
	}
	if len(rows) != 1 {
		return 0, 0, errors.New("decode ClickHouse log counts")
	}
	return rows[0].Logs, rows[0].Uncorrelated, nil
}
