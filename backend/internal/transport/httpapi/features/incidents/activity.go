package incidents

import (
	"context"
	"errors"
	"net/http"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/openapi"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

func (handler *Handler) activityRoutes() []api.Route {
	return []api.Route{
		{Path: "/api/v1/incidents/{incidentID}/activity", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: []string{"incidents"}, OperationID: "listIncidentActivity", Query: []string{"Limit", "Cursor"}, Handler: handler.listActivity, Response: openapi.Page[incident.Activity]()},
		{Path: "/api/v1/incidents/{incidentID}/notes", Method: http.MethodPost, Scope: auth.ScopeWrite, Tags: []string{"incidents"}, OperationID: "addIncidentNote", RequestBody: true, Handler: handler.addNote, Request: openapi.TypeOf[noteRequest](), Response: openapi.Object[incident.Activity]()},
		{Path: "/api/v1/incidents/{incidentID}/assignee", Method: http.MethodPut, Scope: auth.ScopeWrite, Tags: []string{"incidents"}, OperationID: "assignIncident", RequestBody: true, Handler: handler.assign, Request: openapi.TypeOf[assignRequest](), Response: openapi.Object[incident.Incident]()},
	}
}

type noteRequest struct {
	Body string `json:"body"`
}

// assignRequest names the new owner; an empty user_id takes the current one away.
type assignRequest struct {
	UserID string `json:"user_id"`
}

func (handler *Handler) listActivity(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	writeChildPage(handler, responseWriter, request, principal, "list incident activity",
		func(ctx context.Context, incidentID string, page api.Page) ([]incident.Activity, error) {
			return handler.backend.ListIncidentActivity(ctx, principal.ProjectID, principal.EnvironmentID, incidentID, page.Limit, page.Before, page.CursorID)
		},
		func(activity incident.Activity) render.PageCursor {
			return render.PageCursor{At: activity.CreatedAt, ID: activity.ID}
		})
}

func (handler *Handler) addNote(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	incidentID := request.PathValue("incidentID")
	var payload noteRequest
	if !render.RequireUUID(responseWriter, incidentID) || !api.DecodeBody(responseWriter, request, &payload) {
		return
	}
	body, noteError := incident.NormalizeNote(payload.Body)
	var note incident.Activity
	if noteError == nil {
		note, noteError = handler.backend.AddIncidentNote(request.Context(), principal.ProjectID, principal.EnvironmentID, incidentID, body, principal.Actor())
	}
	if !handler.writeActivityError(responseWriter, request, "add incident note", noteError) {
		render.WriteJSON(responseWriter, http.StatusCreated, note)
	}
}

func (handler *Handler) assign(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	incidentID := request.PathValue("incidentID")
	var payload assignRequest
	if !render.RequireUUID(responseWriter, incidentID) || !api.DecodeBody(responseWriter, request, &payload) {
		return
	}
	var record incident.Incident
	assignError := incident.ErrInvalidAssignee
	if payload.UserID == "" || telemetry.ValidUUID(payload.UserID) {
		record, assignError = handler.backend.AssignIncident(request.Context(), principal.ProjectID, principal.EnvironmentID, incidentID, payload.UserID, principal.Actor())
	}
	if !handler.writeActivityError(responseWriter, request, "assign incident", assignError) {
		render.WriteJSON(responseWriter, http.StatusOK, record)
	}
}

func (handler *Handler) writeActivityError(responseWriter http.ResponseWriter, request *http.Request, operation string, cause error) bool {
	switch {
	case cause == nil:
		return false
	case errors.Is(cause, incident.ErrNotFound):
		render.WriteNotFound(responseWriter, "incident")
	case errors.Is(cause, incident.ErrInvalidNote):
		render.WriteAPIError(responseWriter, http.StatusBadRequest, "INVALID_REQUEST", incident.ErrInvalidNote.Error())
	case errors.Is(cause, incident.ErrInvalidAssignee):
		render.WriteAPIError(responseWriter, http.StatusBadRequest, "INVALID_ASSIGNEE", incident.ErrInvalidAssignee.Error())
	default:
		handler.errors.Internal(responseWriter, request, operation, cause)
	}
	return true
}
