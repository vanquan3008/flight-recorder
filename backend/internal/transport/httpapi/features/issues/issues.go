// Package issues serves issues, their latest failure with its stack trace, and status changes.
package issues

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/issue"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/openapi"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

type Backend interface {
	ListIssues(context.Context, string, issue.Filter) ([]issue.Issue, error)
	GetIssue(context.Context, string, string, string) (issue.Issue, error)
	UpdateIssueStatus(context.Context, string, string, string, string) (issue.Issue, error)
}

// EventBackend reads an issue's latest failure from telemetry storage.
type EventBackend interface {
	LatestIssueEvent(context.Context, string, string, issue.Issue) (issue.Event, bool, error)
}

type Handler struct {
	backend Backend
	events  EventBackend
	errors  api.Errors
}

// New takes an optional events backend; without it the latest-event route answers 501.
func New(backend Backend, events EventBackend, logger *slog.Logger) *Handler {
	return &Handler{backend: backend, events: events, errors: api.Errors{Logger: logger}}
}

func (handler *Handler) Routes() []api.Route {
	return []api.Route{
		{Path: "/api/v1/issues", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: []string{"issues"}, OperationID: "listIssues", Query: []string{"Limit", "Cursor", "Service", "Status"}, Handler: handler.list, Response: openapi.Page[issue.Issue]()},
		{Path: "/api/v1/issues/{issueID}", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: []string{"issues"}, OperationID: "getIssue", Handler: handler.get, Response: openapi.Object[issue.Issue]()},
		{Path: "/api/v1/issues/{issueID}/latest-event", Method: http.MethodGet, Scope: auth.ScopeRead, TelemetryQuery: true, Tags: []string{"issues"}, OperationID: "getIssueLatestEvent", Handler: handler.latestEvent, Response: openapi.Object[issue.Event]()},
		{Path: "/api/v1/issues/{issueID}", Method: http.MethodPatch, Scope: auth.ScopeWrite, Tags: []string{"issues"}, OperationID: "updateIssue", RequestBody: true, Handler: handler.update, Request: openapi.TypeOf[updateIssueRequest](), Response: openapi.Object[issue.Issue]()},
	}
}

type updateIssueRequest struct {
	Status string `json:"status"`
}

func (handler *Handler) list(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	filter, parseError := parseFilter(request)
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	filter.EnvironmentID = principal.EnvironmentID
	issues, queryError := handler.backend.ListIssues(request.Context(), principal.ProjectID, filter)
	if queryError != nil {
		handler.errors.Internal(responseWriter, request, "list issues", queryError)
		return
	}
	render.WritePage(responseWriter, issues, filter.Limit, func(record issue.Issue) render.PageCursor {
		return render.PageCursor{At: record.LastSeenAt, ID: record.ID}
	})
}

func (handler *Handler) get(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	if record, ok := handler.load(responseWriter, request, principal); ok {
		render.WriteJSON(responseWriter, http.StatusOK, record)
	}
}

func (handler *Handler) latestEvent(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	if handler.events == nil {
		render.WriteAPIError(responseWriter, http.StatusNotImplemented, "NOT_IMPLEMENTED", "issue events are unavailable")
		return
	}
	record, ok := handler.load(responseWriter, request, principal)
	if !ok {
		return
	}
	event, found, queryError := handler.events.LatestIssueEvent(request.Context(), principal.ProjectID, principal.EnvironmentID, record)
	switch {
	case queryError != nil:
		handler.errors.Internal(responseWriter, request, "get issue latest event", queryError)
	case !found:
		render.WriteNotFound(responseWriter, "issue event")
	default:
		render.WriteJSON(responseWriter, http.StatusOK, event)
	}
}

func (handler *Handler) update(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	issueID := request.PathValue("issueID")
	if !render.RequireUUID(responseWriter, issueID) {
		return
	}
	var payload updateIssueRequest
	if decodeError := render.DecodeJSONBody(request, &payload); decodeError != nil {
		render.WriteAPIError(responseWriter, http.StatusBadRequest, "INVALID_REQUEST", "request body must contain a status")
		return
	}
	status, valid := issue.NormalizeStatus(payload.Status)
	if !valid {
		render.WriteAPIError(responseWriter, http.StatusBadRequest, "INVALID_REQUEST", "issue status is invalid")
		return
	}
	record, updateError := handler.backend.UpdateIssueStatus(request.Context(), principal.ProjectID, principal.EnvironmentID, issueID, status)
	switch {
	case errors.Is(updateError, issue.ErrNotFound):
		render.WriteNotFound(responseWriter, "issue")
	case errors.Is(updateError, issue.ErrInvalidTransition):
		render.WriteAPIError(responseWriter, http.StatusConflict, "INVALID_STATUS_TRANSITION", "issue status transition is not allowed")
	case updateError != nil:
		handler.errors.Internal(responseWriter, request, "update issue", updateError)
	default:
		render.WriteJSON(responseWriter, http.StatusOK, record)
	}
}

// load resolves the issueID path value within the caller's project and environment, answering
// 400 or 404 itself when it cannot.
func (handler *Handler) load(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) (issue.Issue, bool) {
	issueID := request.PathValue("issueID")
	if !render.RequireUUID(responseWriter, issueID) {
		return issue.Issue{}, false
	}
	record, queryError := handler.backend.GetIssue(request.Context(), principal.ProjectID, principal.EnvironmentID, issueID)
	if queryError != nil {
		handler.errors.Internal(responseWriter, request, "get issue", queryError)
		return issue.Issue{}, false
	}
	if record.ID == "" {
		render.WriteNotFound(responseWriter, "issue")
		return issue.Issue{}, false
	}
	return record, true
}

func parseFilter(request *http.Request) (issue.Filter, error) {
	values := request.URL.Query()
	limit, parseError := render.ParsePageSize(values.Get("limit"))
	if parseError != nil {
		return issue.Filter{}, parseError
	}
	status := strings.ToUpper(strings.TrimSpace(values.Get("status")))
	if status != "" {
		if _, valid := issue.NormalizeStatus(status); !valid {
			return issue.Filter{}, errors.New("issue status is invalid")
		}
	}
	cursor, parseError := render.ParsePageCursor(values.Get("cursor"), telemetry.ValidUUID)
	if parseError != nil {
		return issue.Filter{}, parseError
	}
	return issue.Filter{
		Service: strings.TrimSpace(values.Get("service")), Status: status,
		Before: cursor.At, CursorID: cursor.ID, Limit: limit,
	}, nil
}
