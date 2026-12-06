package failures

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/issue"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

type latestRecord struct {
	ID           string    `ch:"id"`
	OccurredAt   time.Time `ch:"occurred_at"`
	ServiceName  string    `ch:"service_name"`
	TraceID      string    `ch:"trace_id"`
	Operation    string    `ch:"operation"`
	ErrorType    string    `ch:"error_type"`
	ErrorMessage string    `ch:"error_message"`
	HTTPStatus   uint16    `ch:"http_status"`
	Stacktrace   string    `ch:"stacktrace"`
}

// LatestFailure returns the newest stored failure with the fingerprint within [from, to], or false
// when none is stored there.
func (store *Failures) LatestFailure(ctx context.Context, projectID, environmentID, fingerprint string, from, to time.Time) (issue.Event, bool, error) {
	if fingerprint == "" || from.IsZero() || to.Before(from) {
		return issue.Event{}, false, nil
	}
	where, parameters, err := client.Scope(projectID, environmentID)
	if err != nil {
		return issue.Event{}, false, err
	}
	where = client.AddTime(where, parameters, "occurred_at", "from", ">=", from)
	where = client.AddTime(where, parameters, "occurred_at", "to", "<=", to)
	where = client.AddEquals(where, parameters, [3]string{"fingerprint", "fingerprint", fingerprint})
	rows, err := client.QueryRows[latestRecord](ctx, store.client, fmt.Sprintf(latestFailureSQL, strings.Join(where, " AND ")), parameters)
	if err != nil || len(rows) == 0 {
		return issue.Event{}, false, err
	}
	row := rows[0]
	event := issue.Event{
		EventID: row.ID, OccurredAt: row.OccurredAt, ServiceName: row.ServiceName, TraceID: row.TraceID,
		Operation: row.Operation, ErrorType: row.ErrorType, ErrorMessage: row.ErrorMessage, Stacktrace: row.Stacktrace,
	}
	if row.HTTPStatus > 0 {
		status := int(row.HTTPStatus)
		event.HTTPStatus = &status
	}
	return event, true, nil
}
