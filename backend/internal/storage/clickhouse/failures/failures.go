package failures

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// Columns are the stored failure columns; the schema check selects them.
const Columns = `event_id, occurred_at, service_name, trace_id, event_type, operation, error_type, error_message, http_status, fingerprint, stacktrace`

type storedFailure struct {
	ProjectID     string    `ch:"project_id"`
	EnvironmentID string    `ch:"environment_id"`
	EventID       string    `ch:"event_id"`
	OccurredAt    time.Time `ch:"occurred_at"`
	ServiceName   string    `ch:"service_name"`
	TraceID       string    `ch:"trace_id"`
	EventType     string    `ch:"event_type"`
	Operation     string    `ch:"operation"`
	ErrorType     string    `ch:"error_type"`
	ErrorMessage  string    `ch:"error_message"`
	HTTPStatus    uint16    `ch:"http_status"`
	Fingerprint   string    `ch:"fingerprint"`
	Stacktrace    string    `ch:"stacktrace"`
}

// StoreFailures records the failing events of one scope. The caller has already chosen them
// with incident.Candidate.
func (store *Failures) StoreFailures(ctx context.Context, projectID, environmentID string, events []telemetry.Event) error {
	if err := client.ValidateScope(projectID, environmentID); err != nil {
		return err
	}
	rows := make([]storedFailure, 0, len(events))
	for _, event := range events {
		if event.ProjectID != projectID || event.EnvironmentID != environmentID {
			return fmt.Errorf("ClickHouse failure ingestion scope mismatch: %w", telemetry.ErrInvalidEvent)
		}
		if err := event.Validate(); err != nil {
			return err
		}
		rows = append(rows, failureRow(event))
	}
	return client.Insert(ctx, store.client, "tracepilot_failure_events", rows)
}

func failureRow(event telemetry.Event) storedFailure {
	var status uint16
	if event.HTTPStatus > 0 && event.HTTPStatus <= math.MaxUint16 {
		status = uint16(event.HTTPStatus)
	}
	return storedFailure{
		ProjectID: event.ProjectID, EnvironmentID: event.EnvironmentID, EventID: event.ID,
		OccurredAt: event.Timestamp.UTC(), ServiceName: event.ServiceName, TraceID: event.TraceID,
		EventType: string(event.Type), Operation: event.Operation, ErrorType: event.ErrorType,
		ErrorMessage: event.ErrorMessage, HTTPStatus: status,
		Fingerprint: incident.Fingerprint(event), Stacktrace: event.Stacktrace,
	}
}

type failureRecord struct {
	ID           string    `ch:"id"`
	OccurredAt   time.Time `ch:"occurred_at"`
	ServiceName  string    `ch:"service_name"`
	TraceID      string    `ch:"trace_id"`
	EventType    string    `ch:"event_type"`
	Operation    string    `ch:"operation"`
	ErrorType    string    `ch:"error_type"`
	ErrorMessage string    `ch:"error_message"`
	HTTPStatus   uint16    `ch:"http_status"`
}

// FailureEvents returns the stored failures among ids that occurred within [from, to]. An ID
// with no stored failure, such as one past retention, is left out.
func (store *Failures) FailureEvents(ctx context.Context, projectID, environmentID string, ids []string, from, to time.Time) ([]incident.Event, error) {
	valid := make([]string, 0, len(ids))
	for _, id := range ids {
		if telemetry.ValidUUID(id) {
			valid = append(valid, id)
		}
	}
	if len(valid) == 0 || from.IsZero() || to.Before(from) {
		return nil, nil
	}
	where, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return nil, err
	}
	// The sort key leads with the time, so the range selects a few granules before the ID test.
	where = client.AddTime(where, parameters, "occurred_at", "from", ">=", from)
	where = client.AddTime(where, parameters, "occurred_at", "to", "<=", to)
	where = append(where, client.InUUIDs("event_id", "event_", valid, parameters))
	rows, err := client.QueryRows[failureRecord](ctx, store.client, fmt.Sprintf(failureEventsSQL, strings.Join(where, " AND ")), parameters)
	if err != nil {
		return nil, err
	}
	events := make([]incident.Event, 0, len(rows))
	for _, row := range rows {
		events = append(events, row.event())
	}
	return events, nil
}

func (row failureRecord) event() incident.Event {
	event := incident.Event{
		EventID: row.ID, OccurredAt: row.OccurredAt, ServiceName: row.ServiceName, TraceID: row.TraceID,
		EventType: row.EventType, Operation: row.Operation, ErrorType: row.ErrorType, ErrorMessage: row.ErrorMessage,
	}
	if row.HTTPStatus > 0 {
		status := int(row.HTTPStatus)
		event.HTTPStatus = &status
	}
	return event
}
