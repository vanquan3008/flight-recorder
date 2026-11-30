package logs

import (
	"context"
	"errors"
	"fmt"
	"strconv"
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
	where, parameters, err := store.logFilter(projectID, filter)
	if err != nil {
		return nil, false, err
	}
	parameters["limit"] = strconv.Itoa(filter.Limit + 1)
	keys, err := store.readLogKeys(ctx, fmt.Sprintf(listLogKeysSQL, strings.Join(where, " AND "), client.FinalSettings), parameters)
	if err != nil {
		return nil, false, err
	}
	if len(keys) == 0 {
		return []query.LogRecord{}, false, nil
	}
	where, parameters, err = client.Scope(projectID, filter.EnvironmentID)
	if err != nil {
		return nil, false, err
	}
	where = client.AddTime(where, parameters, "occurred_at", "page_from", ">=", keys[len(keys)-1].OccurredAt)
	where = client.AddTime(where, parameters, "occurred_at", "page_to", "<=", keys[0].OccurredAt)
	ids := make([]string, len(keys))
	for index, key := range keys {
		ids[index] = key.ID
	}
	where = append(where, client.InUUIDs("event_id", "event_", ids, parameters))
	parameters["limit"] = strconv.Itoa(len(keys))
	rows, err := store.client.Query(ctx, fmt.Sprintf(listLogsSQL, Columns, strings.Join(where, " AND "), client.FinalSettings), parameters,
		client.Settings{"max_block_size": 1, "preferred_block_size_bytes": 1 << 20})
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	return readLogPage(rows, filter.Limit)
}

type logKey struct {
	OccurredAt time.Time `ch:"occurred_at"`
	ID         string    `ch:"id"`
}

func (store *Logs) readLogKeys(ctx context.Context, sql string, parameters map[string]string) ([]logKey, error) {
	keys, err := client.QueryRows[logKey](ctx, store.client, sql, parameters)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if key.OccurredAt.IsZero() || !telemetry.ValidUUID(key.ID) {
			return nil, errors.New("decode ClickHouse logs")
		}
	}
	return keys, nil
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
	rows, err := store.readLogs(ctx, fmt.Sprintf(getLogSQL, Columns, strings.Join(where, " AND "), client.FinalSettings), parameters)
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
	rows, err := client.QueryRows[logCounts](ctx, store.client, fmt.Sprintf(logQualitySQL, strings.Join(where, " AND "), client.FinalSettings), parameters)
	if err != nil {
		return 0, 0, err
	}
	if len(rows) != 1 {
		return 0, 0, errors.New("decode ClickHouse log counts")
	}
	return rows[0].Logs, rows[0].Uncorrelated, nil
}
