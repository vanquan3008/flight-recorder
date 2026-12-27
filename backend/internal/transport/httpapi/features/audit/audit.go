// Package audit lists and exports project and platform audit trails.
package audit

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/openapi"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

const auditExportPage = 500

type Backend interface {
	api.ExportRecorder
	ListAuditEvents(context.Context, string, auth.AuditFilter) ([]auth.AuditEvent, error)
	ListPlatformAuditEvents(context.Context, auth.AuditFilter) ([]auth.AuditEvent, error)
}

type Handler struct {
	backend Backend
	errors  api.Errors
}

func New(backend Backend, logger *slog.Logger) *Handler {
	return &Handler{backend: backend, errors: api.Errors{Logger: logger}}
}

func (handler *Handler) Routes() []api.Route {
	filters := []string{"From", "To", "AuditAction", "AuditActor"}
	return []api.Route{
		{
			Path: "/api/v1/audit-events", Method: http.MethodGet, Scope: auth.ScopeAdmin,
			Tags: []string{"audit"}, OperationID: "listAuditEvents",
			Query:   slices.Concat([]string{"Limit", "Cursor"}, filters),
			Handler: handler.listProject, Response: openapi.Page[auth.AuditEvent](),
		},
		{
			Path: "/api/v1/audit-events/export", Method: http.MethodGet, Scope: auth.ScopeAdmin,
			Tags: []string{"audit"}, OperationID: "exportAuditEvents",
			Query:   slices.Concat(api.ExportParameters, filters),
			Handler: handler.exportProject, Response: openapi.File(), Export: true,
		},
		{
			Path: "/api/v1/platform/audit-events", Method: http.MethodGet, Scope: auth.ScopePlatform,
			Tags: []string{"audit"}, OperationID: "listPlatformAuditEvents",
			Query:   slices.Concat([]string{"Limit", "Cursor"}, filters),
			Handler: handler.listPlatform, Response: openapi.Page[auth.AuditEvent](),
		},
		{
			Path: "/api/v1/platform/audit-events/export", Method: http.MethodGet, Scope: auth.ScopePlatform,
			Tags: []string{"audit"}, OperationID: "exportPlatformAuditEvents",
			Query:   slices.Concat(api.ExportParameters, filters),
			Handler: handler.exportPlatform, Response: openapi.File(), Export: true,
		},
		// changes are read from /api/v1/audit-events, which the super administrator reaches as an owner.
	}
}

func (handler *Handler) projectReader(projectID string) reader {
	return func(ctx context.Context, filter auth.AuditFilter) ([]auth.AuditEvent, error) {
		return handler.backend.ListAuditEvents(ctx, projectID, filter)
	}
}

func (handler *Handler) listProject(w http.ResponseWriter, r *http.Request, principal auth.Principal) {
	handler.list(w, r, handler.projectReader(principal.ProjectID))
}

func (handler *Handler) exportProject(w http.ResponseWriter, r *http.Request, principal auth.Principal) {
	handler.export(w, r, principal.ProjectID, principal.Actor(), handler.projectReader(principal.ProjectID))
}

func (handler *Handler) listPlatform(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
	handler.list(w, r, handler.backend.ListPlatformAuditEvents)
}

func (handler *Handler) exportPlatform(w http.ResponseWriter, r *http.Request, principal auth.Principal) {
	handler.export(w, r, "", principal.Actor(), handler.backend.ListPlatformAuditEvents)
}

// reader reads one page of a trail; it returns up to one entry more than the limit.
type reader func(context.Context, auth.AuditFilter) ([]auth.AuditEvent, error)

// list answers a page of an audit trail, newest first.
func (handler *Handler) list(responseWriter http.ResponseWriter, request *http.Request, read reader) {
	filter, parseError := parseAuditFilter(request)
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	api.ListPage(responseWriter, request, func(page api.Page) ([]auth.AuditEvent, error) {
		filter.Before, filter.CursorID, filter.Limit = page.Before, page.CursorID, page.Limit
		return read(request.Context(), filter)
	}, func(event auth.AuditEvent) render.PageCursor {
		return render.PageCursor{At: event.CreatedAt, ID: event.ID}
	}, func(listError error) {
		handler.errors.Identity(responseWriter, request, "list audit events", listError)
	})
}

// export streams an audit trail after recording the export in the same trail.
func (handler *Handler) export(responseWriter http.ResponseWriter, request *http.Request, projectID string, actor auth.Actor, read reader) {
	export, parseError := api.ParseExport(request.URL.Query())
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	filter, parseError := parseAuditFilter(request)
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	if recordError := handler.backend.RecordExport(request.Context(), projectID, actor, "audit", map[string]any{
		"format": export.Format(), "limit": export.Limit, "action": api.AuditText(filter.Action), "from": optionalTime(filter.From), "to": optionalTime(filter.To),
	}); recordError != nil {
		handler.errors.Internal(responseWriter, request, "record audit export", recordError)
		return
	}
	api.WriteExport(handler.errors, responseWriter, request, export, api.ExportSource[auth.AuditEvent]{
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
		return auth.AuditFilter{}, errors.New("actor must be a user ID")
	}
	return auth.AuditFilter{Action: strings.TrimSpace(values.Get("action")), ActorUserID: actor, From: from, To: to}, nil
}

func optionalTime(at time.Time) any {
	if at.IsZero() {
		return nil
	}
	return at.UTC().Format(time.RFC3339)
}
