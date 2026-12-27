// Package alerts serves an environment's alert rules, their alerts, and previews of a rule.
package alerts

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/openapi"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

type Backend interface {
	ListAlertRules(ctx context.Context, projectID, environmentID string, limit int, before time.Time, cursorID string) ([]alert.Rule, error)
	CreateAlertRule(ctx context.Context, projectID, environmentID string, actor auth.Actor, definition alert.Definition, enabled bool) (alert.Rule, error)
	UpdateAlertRule(ctx context.Context, projectID, environmentID, ruleID string, actor auth.Actor, definition alert.Definition, enabled *bool) (alert.Rule, error)
	SnoozeAlertRule(ctx context.Context, projectID, environmentID, ruleID string, actor auth.Actor, until time.Time) (alert.Rule, error)
	DeleteAlertRule(ctx context.Context, projectID, environmentID, ruleID string, actor auth.Actor) error
}

// Previewer replays a rule over past telemetry.
type Previewer interface {
	PreviewAlertRule(ctx context.Context, projectID, environmentID string, definition alert.Definition) (alert.Preview, error)
}

type Handler struct {
	backend   Backend
	previewer Previewer
	errors    api.Errors
	now       func() time.Time
}

func New(backend Backend, previewer Previewer, logger *slog.Logger) *Handler {
	return &Handler{backend: backend, previewer: previewer, errors: api.Errors{Logger: logger}, now: time.Now}
}

func (handler *Handler) Routes() []api.Route {
	tags := []string{"alerts"}
	return []api.Route{
		{Path: "/api/v1/alert-rules", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: tags, OperationID: "listAlertRules", Query: []string{"Limit", "Cursor"}, Handler: handler.list, Response: openapi.Page[alert.Rule]()},
		{Path: "/api/v1/alert-rules", Method: http.MethodPost, Scope: auth.ScopeAdmin, Tags: tags, OperationID: "createAlertRule", RequestBody: true, Handler: handler.create, Request: openapi.TypeOf[ruleRequest](), Response: openapi.Object[alert.Rule]()},
		{Path: "/api/v1/alert-rules/preview", Method: http.MethodPost, Scope: auth.ScopeAdmin, Tags: tags, OperationID: "previewAlertRule", SuccessStatus: http.StatusOK, RequestBody: true, Handler: handler.preview, Request: openapi.TypeOf[alert.Definition](), Response: openapi.Object[alert.Preview]()},
		{Path: "/api/v1/alert-rules/{ruleID}", Method: http.MethodPut, Scope: auth.ScopeAdmin, Tags: tags, OperationID: "updateAlertRule", RequestBody: true, Handler: handler.update, Request: openapi.TypeOf[ruleRequest](), Response: openapi.Object[alert.Rule]()},
		{Path: "/api/v1/alert-rules/{ruleID}", Method: http.MethodDelete, Scope: auth.ScopeAdmin, Tags: tags, OperationID: "deleteAlertRule", Handler: handler.delete, Response: openapi.Empty()},
		{Path: "/api/v1/alert-rules/{ruleID}/snooze", Method: http.MethodPost, Scope: auth.ScopeAdmin, Tags: tags, OperationID: "snoozeAlertRule", SuccessStatus: http.StatusOK, RequestBody: true, Handler: handler.snooze, Request: openapi.TypeOf[snoozeRequest](), Response: openapi.Object[alert.Rule]()},
	}
}

// ruleRequest leaves enabled out to create an active rule or to keep the current setting.
type ruleRequest struct {
	alert.Definition
	Enabled *bool `json:"enabled"`
}

// snoozeRequest keeps a rule quiet for some minutes. Zero wakes it.
type snoozeRequest struct {
	Minutes *int `json:"minutes"`
}

func (handler *Handler) list(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	api.ListPage(responseWriter, request, func(page api.Page) ([]alert.Rule, error) {
		return handler.backend.ListAlertRules(request.Context(), principal.ProjectID, principal.EnvironmentID, page.Limit, page.Before, page.CursorID)
	}, func(rule alert.Rule) render.PageCursor {
		return render.PageCursor{At: rule.CreatedAt, ID: rule.ID}
	}, func(queryError error) {
		handler.errors.Internal(responseWriter, request, "list alert rules", queryError)
	})
}

func (handler *Handler) create(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	var payload ruleRequest
	if !api.DecodeBody(responseWriter, request, &payload) {
		return
	}
	enabled := payload.Enabled == nil || *payload.Enabled
	rule, err := handler.backend.CreateAlertRule(request.Context(), principal.ProjectID, principal.EnvironmentID, principal.Actor(), payload.Definition, enabled)
	if !handler.failed(responseWriter, request, "create alert rule", err) {
		render.WriteJSON(responseWriter, http.StatusCreated, rule)
	}
}

func (handler *Handler) update(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	ruleID := request.PathValue("ruleID")
	var payload ruleRequest
	if !render.RequireUUID(responseWriter, ruleID) || !api.DecodeBody(responseWriter, request, &payload) {
		return
	}
	rule, err := handler.backend.UpdateAlertRule(request.Context(), principal.ProjectID, principal.EnvironmentID, ruleID, principal.Actor(), payload.Definition, payload.Enabled)
	if !handler.failed(responseWriter, request, "update alert rule", err) {
		render.WriteJSON(responseWriter, http.StatusOK, rule)
	}
}

func (handler *Handler) snooze(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	ruleID := request.PathValue("ruleID")
	var payload snoozeRequest
	if !render.RequireUUID(responseWriter, ruleID) || !api.DecodeBody(responseWriter, request, &payload) {
		return
	}
	longest := int(alert.MaxSnooze / time.Minute)
	if payload.Minutes == nil || *payload.Minutes < 0 || *payload.Minutes > longest {
		render.WriteAPIError(responseWriter, http.StatusBadRequest, "INVALID_REQUEST", fmt.Sprintf("minutes must be between 0 and %d", longest))
		return
	}
	var until time.Time
	if *payload.Minutes > 0 {
		until = handler.now().UTC().Add(time.Duration(*payload.Minutes) * time.Minute)
	}
	rule, err := handler.backend.SnoozeAlertRule(request.Context(), principal.ProjectID, principal.EnvironmentID, ruleID, principal.Actor(), until)
	if !handler.failed(responseWriter, request, "snooze alert rule", err) {
		render.WriteJSON(responseWriter, http.StatusOK, rule)
	}
}

func (handler *Handler) delete(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	ruleID := request.PathValue("ruleID")
	if !render.RequireUUID(responseWriter, ruleID) {
		return
	}
	err := handler.backend.DeleteAlertRule(request.Context(), principal.ProjectID, principal.EnvironmentID, ruleID, principal.Actor())
	if !handler.failed(responseWriter, request, "delete alert rule", err) {
		responseWriter.WriteHeader(http.StatusNoContent)
	}
}

func (handler *Handler) preview(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	var definition alert.Definition
	if !api.DecodeBody(responseWriter, request, &definition) {
		return
	}
	preview, err := handler.previewer.PreviewAlertRule(request.Context(), principal.ProjectID, principal.EnvironmentID, definition)
	if !handler.failed(responseWriter, request, "preview alert rule", err) {
		render.WriteJSON(responseWriter, http.StatusOK, preview)
	}
}

// failed maps an error to HTTP and reports whether it answered the request.
func (handler *Handler) failed(responseWriter http.ResponseWriter, request *http.Request, operation string, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, alert.ErrInvalidRule):
		render.WriteAPIError(responseWriter, http.StatusBadRequest, "INVALID_REQUEST", strings.TrimPrefix(err.Error(), alert.ErrInvalidRule.Error()+": "))
	case errors.Is(err, alert.ErrNameExists):
		render.WriteAPIError(responseWriter, http.StatusConflict, "ALERT_RULE_NAME_EXISTS", "an alert rule with this name already exists in this environment")
	case errors.Is(err, alert.ErrTooManyRules):
		render.WriteAPIError(responseWriter, http.StatusConflict, "ALERT_RULE_LIMIT", fmt.Sprintf("this environment already has %d alert rules, the limit", alert.MaxRulesPerEnvironment))
	case errors.Is(err, alert.ErrRuleNotFound):
		render.WriteNotFound(responseWriter, "alert rule")
	default:
		handler.errors.Internal(responseWriter, request, operation, err)
	}
	return true
}
