package logs

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

// exportPage is the most logs the store reads at once.
const exportPage = 1000

// export streams the logs a search matches, newest first, with the reads the log list uses. The audit
// entry is written first: logs that cannot be accounted for do not leave.
func (handler *Handler) export(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	values := request.URL.Query()
	export, parseError := api.ParseExport(values)
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	filter, cursor, parseError := parseFilter(values)
	switch {
	case parseError != nil:
	case cursor.ID != "":
		parseError = errors.New("an export does not take a cursor")
	case filter.TraceID == "" && (filter.From.IsZero() || filter.To.IsZero()):
		parseError = errors.New("a log export requires from and to, or a traceId")
	}
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	filter.EnvironmentID = principal.EnvironmentID
	// Search text and attribute values can be personal data, so the entry only says that they were used.
	if recordError := handler.recorder.RecordExport(request.Context(), principal.ProjectID, principal.Actor(), "logs", map[string]any{
		"environment_id": principal.EnvironmentID, "format": export.Format(), "limit": export.Limit,
		"from": values.Get("from"), "to": values.Get("to"), "service": api.AuditText(filter.Service), "severity": api.AuditText(filter.Severity), "trace_id": filter.TraceID,
		"searched_text": filter.Search != "", "attribute_filters": len(filter.Attributes),
	}); recordError != nil {
		handler.errors.Internal(responseWriter, request, "record log export", recordError)
		return
	}
	api.WriteExport(handler.errors, responseWriter, request, export, api.ExportSource[query.LogRecord]{
		Name: "logs", PageSize: exportPage,
		Next: func(limit int) ([]query.LogRecord, bool, error) {
			filter.Limit = limit
			records, more, err := handler.backend.ListLogs(request.Context(), principal.ProjectID, filter)
			if len(records) > 0 {
				last := records[len(records)-1]
				filter.Before, filter.CursorID = last.OccurredAt, last.EventID
			}
			return records, more, err
		},
		Columns: []string{"occurred_at", "severity", "service", "body", "trace_id", "span_id", "event_id", "attributes", "resource_attributes"},
		Row: func(record query.LogRecord) []string {
			return []string{record.OccurredAt.Format(time.RFC3339Nano), record.SeverityText, record.ServiceName, bodyText(record), record.TraceID, record.SpanID,
				record.EventID, string(record.Attributes), string(record.ResourceAttributes)}
		},
	})
}

// bodyText writes a plain string body without its JSON quotes; structured bodies stay JSON.
func bodyText(record query.LogRecord) string {
	var text string
	if json.Unmarshal(record.Body, &text) == nil {
		return text
	}
	return string(record.Body)
}
