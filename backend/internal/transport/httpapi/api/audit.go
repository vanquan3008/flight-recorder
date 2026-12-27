package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

const auditExportPage = 500

// AuditParameters are the OpenAPI names of the filters an audit trail accepts.
var AuditParameters = []string{"From", "To", "AuditAction", "AuditActor"}

// ExportRecorder records in the audit trail that somebody took data out of the system.
type ExportRecorder interface {
	RecordExport(ctx context.Context, projectID string, actor auth.Actor, kind string, detail map[string]any) error
}

// AuditReader reads one page of a trail; it returns up to one entry more than the limit.
type AuditReader func(context.Context, auth.AuditFilter) ([]auth.AuditEvent, error)

// ListAudit answers a page of an audit trail, newest first.
func (errs Errors) ListAudit(responseWriter http.ResponseWriter, request *http.Request, read AuditReader) {
	filter, parseError := parseAuditFilter(request)
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	ListPage(responseWriter, request, func(page Page) ([]auth.AuditEvent, error) {
		filter.Before, filter.CursorID, filter.Limit = page.Before, page.CursorID, page.Limit
		return read(request.Context(), filter)
	}, func(event auth.AuditEvent) render.PageCursor {
		return render.PageCursor{At: event.CreatedAt, ID: event.ID}
	}, func(listError error) { errs.Identity(responseWriter, request, "list audit events", listError) })
}

// ExportAudit streams an audit trail after recording the export in the same trail.
func (errs Errors) ExportAudit(responseWriter http.ResponseWriter, request *http.Request, projectID string, actor auth.Actor, recorder ExportRecorder, read AuditReader) {
	export, parseError := ParseExport(request.URL.Query())
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	filter, parseError := parseAuditFilter(request)
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	if recordError := recorder.RecordExport(request.Context(), projectID, actor, "audit", map[string]any{
		"format": export.Format(), "limit": export.Limit, "action": AuditText(filter.Action), "from": optionalTime(filter.From), "to": optionalTime(filter.To),
	}); recordError != nil {
		errs.Internal(responseWriter, request, "record audit export", recordError)
		return
	}
	WriteExport(errs, responseWriter, request, export, ExportSource[auth.AuditEvent]{
		Name: "audit", PageSize: auditExportPage,
		Next: func(limit int) ([]auth.AuditEvent, bool, error) {
			filter.Limit = limit
			events, err := read(request.Context(), filter)
			more := len(events) > limit
			events = events[:min(len(events), limit)]
			if len(events) > 0 {
				last := events[len(events)-1]
				filter.Before, filter.CursorID = last.CreatedAt, last.ID
			}
			return events, more, err
		},
		Columns: []string{"created_at", "action", "actor_user_id", "target_type", "target_id", "client_ip", "request_id", "user_agent", "detail"},
		Row: func(event auth.AuditEvent) []string {
			detail, _ := json.Marshal(event.Detail)
			return []string{event.CreatedAt.Format(time.RFC3339Nano), event.Action, event.ActorUserID, event.TargetType, event.TargetID,
				event.ClientIP, event.RequestID, event.UserAgent, string(detail)}
		},
	})
}

func parseAuditFilter(request *http.Request) (auth.AuditFilter, error) {
	values := request.URL.Query()
	from, to, parseError := render.ParseTimeRange(values)
	if parseError != nil {
		return auth.AuditFilter{}, parseError
	}
	actor := strings.TrimSpace(values.Get("actor"))
	if actor != "" && !telemetry.ValidUUID(actor) {
		return auth.AuditFilter{}, errInvalidActor
	}
	return auth.AuditFilter{Action: strings.TrimSpace(values.Get("action")), ActorUserID: actor, From: from, To: to}, nil
}

func optionalTime(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.UTC().Format(time.RFC3339)
}
