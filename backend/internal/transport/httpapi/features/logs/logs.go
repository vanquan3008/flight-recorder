// Package logs serves log search and the logs of one trace.
package logs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/openapi"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

const (
	// maxSearchRange bounds a content search, which reads log bodies its index cannot rule out.
	maxSearchRange = 7 * 24 * time.Hour

	maxAttributeFilters    = 10
	maxAttributeFilterSize = 4 << 10
)

type Backend interface {
	ListLogs(context.Context, string, query.LogFilter) ([]query.LogRecord, bool, error)
	LogHistogram(context.Context, string, query.LogFilter) (query.LogHistogram, error)
	GetLog(context.Context, string, string, string) (query.LogRecord, error)
}

type Handler struct {
	backend  Backend
	recorder api.ExportRecorder
	errors   api.Errors
}

// New leaves the export route out when recorder is nil: every export must be on record.
func New(backend Backend, recorder api.ExportRecorder, logger *slog.Logger) *Handler {
	return &Handler{backend: backend, recorder: recorder, errors: api.Errors{Logger: logger}}
}

// Routes are log queries, so they take slots from the log pool.
func (handler *Handler) Routes() []api.Route {
	routes := []api.Route{
		{Path: "/api/v1/traces/{traceID}/logs", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: []string{"traces", "logs"}, OperationID: "listTraceLogs", Query: []string{"Limit", "Cursor", "From", "To", "Service", "LogSeverity", "SpanID", "Search", "Attribute"}, Handler: handler.listForTrace, Response: openapi.Page[query.LogRecord](), LogQuery: true},
		{Path: "/api/v1/logs", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: []string{"logs"}, OperationID: "listLogs", Query: []string{"Limit", "Cursor", "LogListFrom", "To", "Service", "LogSeverity", "TraceID", "SpanID", "Search", "Attribute"}, Handler: handler.list, Response: openapi.Page[query.LogRecord](), LogQuery: true},
		{Path: "/api/v1/logs/histogram", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: []string{"logs"}, OperationID: "logHistogram", Query: []string{"From", "To", "Service", "LogSeverity", "TraceID", "SpanID", "Search", "Attribute"}, Handler: handler.histogram, Response: openapi.Object[query.LogHistogram](), LogQuery: true},
		{Path: "/api/v1/logs/{eventID}", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: []string{"logs"}, OperationID: "getLog", Handler: handler.get, Response: openapi.Object[query.LogRecord](), LogQuery: true},
	}
	if handler.recorder != nil {
		routes = append(routes, api.Route{Path: "/api/v1/logs/export", Method: http.MethodGet, Scope: auth.ScopeRead, Tags: []string{"logs"}, OperationID: "exportLogs",
			Query: slices.Concat(api.ExportParameters, []string{"From", "To", "Service", "LogSeverity", "TraceID", "SpanID", "Search", "Attribute"}), Handler: handler.export, Response: openapi.File(), Export: true})
	}
	return routes
}

func (handler *Handler) listForTrace(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	traceID, ok := render.PathTraceID(responseWriter, request)
	if !ok {
		return
	}
	filter, cursor, parseError := parseFilter(request.URL.Query())
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	filter.TraceID = traceID
	handler.writePage(responseWriter, request, principal, "list trace logs", filter, cursor)
}

func (handler *Handler) list(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	filter, cursor, parseError := parseFilter(request.URL.Query())
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	handler.writePage(responseWriter, request, principal, "list logs", filter, cursor)
}

func (handler *Handler) histogram(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	filter, _, parseError := parseFilter(request.URL.Query())
	if parseError == nil && (filter.From.IsZero() || filter.To.IsZero()) {
		parseError = errors.New("a log histogram requires from and to")
	}
	if parseError != nil {
		render.WriteInvalidQuery(responseWriter, parseError)
		return
	}
	filter.EnvironmentID = principal.EnvironmentID
	histogram, queryError := handler.backend.LogHistogram(request.Context(), principal.ProjectID, filter)
	if queryError != nil {
		handler.errors.Internal(responseWriter, request, "log histogram", queryError)
		return
	}
	render.WriteJSON(responseWriter, http.StatusOK, histogram)
}

func (handler *Handler) get(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal) {
	eventID := request.PathValue("eventID")
	if !render.RequireUUID(responseWriter, eventID) {
		return
	}
	record, queryError := handler.backend.GetLog(request.Context(), principal.ProjectID, principal.EnvironmentID, eventID)
	if queryError != nil {
		handler.errors.Internal(responseWriter, request, "get log", queryError)
		return
	}
	if record.EventID == "" {
		render.WriteNotFound(responseWriter, "log")
		return
	}
	render.WriteJSON(responseWriter, http.StatusOK, record)
}

// writePage scopes a parsed filter to the caller's environment and writes one page of matching logs.
func (handler *Handler) writePage(responseWriter http.ResponseWriter, request *http.Request, principal auth.Principal, operation string, filter query.LogFilter, cursor render.PageCursor) {
	filter.EnvironmentID = principal.EnvironmentID
	filter.Before, filter.CursorID = cursor.At, cursor.ID
	if filter.From.IsZero() && filter.TraceID == "" {
		filter.From = render.WindowStart(filter.To, filter.Before, time.Now())
	}
	logs, more, queryError := handler.backend.ListLogs(request.Context(), principal.ProjectID, filter)
	if queryError != nil {
		handler.errors.Internal(responseWriter, request, operation, queryError)
		return
	}
	if logs == nil {
		logs = []query.LogRecord{}
	}
	page := map[string]any{"data": logs}
	if more && len(logs) > 0 {
		last := logs[len(logs)-1]
		page["next_cursor"] = render.EncodeCursor(render.PageCursor{At: last.OccurredAt, ID: last.EventID})
	}
	render.WriteJSON(responseWriter, http.StatusOK, page)
}

func parseFilter(values url.Values) (query.LogFilter, render.PageCursor, error) {
	limit, parseError := render.ParsePageSize(values.Get("limit"))
	if parseError != nil {
		return query.LogFilter{}, render.PageCursor{}, parseError
	}
	from, to, parseError := render.ParseTimeRange(values)
	if parseError != nil {
		return query.LogFilter{}, render.PageCursor{}, parseError
	}
	search := strings.TrimSpace(values.Get("search"))
	if search != "" && (from.IsZero() || to.IsZero()) {
		return query.LogFilter{}, render.PageCursor{}, errors.New("log content search requires from and to")
	}
	if search != "" && to.Sub(from) > maxSearchRange {
		return query.LogFilter{}, render.PageCursor{}, errors.New("log content search range must not exceed 7 days")
	}
	cursor, parseError := render.ParsePageCursor(values.Get("cursor"), telemetry.ValidUUID)
	if parseError != nil {
		return query.LogFilter{}, render.PageCursor{}, parseError
	}
	traceID, parseError := render.QueryTraceID(values)
	if parseError != nil {
		return query.LogFilter{}, render.PageCursor{}, parseError
	}
	spanID, parseError := render.QuerySpanID(values)
	if parseError != nil {
		return query.LogFilter{}, render.PageCursor{}, parseError
	}
	attributes, parseError := parseAttributes(values["attr"])
	if parseError != nil {
		return query.LogFilter{}, render.PageCursor{}, parseError
	}
	return query.LogFilter{Service: values.Get("service"), Severity: values.Get("severity"), TraceID: traceID, SpanID: spanID, Search: search, Attributes: attributes, From: from, To: to, Limit: limit}, cursor, nil
}

// parseAttributes reads filters written as key=value, or key!=value to exclude the value. The first
// equals sign separates them, so a value may hold more.
func parseAttributes(filters []string) ([]query.AttributeFilter, error) {
	if len(filters) > maxAttributeFilters {
		return nil, fmt.Errorf("at most %d attribute filters are supported", maxAttributeFilters)
	}
	var attributes []query.AttributeFilter
	for _, filter := range filters {
		key, value, found := strings.Cut(filter, "=")
		key, exclude := strings.CutSuffix(key, "!")
		key = strings.TrimSpace(key)
		if !found || key == "" || value == "" || len(filter) > maxAttributeFilterSize {
			return nil, errors.New("attr must be key=value or key!=value, at most 4 KiB long")
		}
		attributes = append(attributes, query.AttributeFilter{Key: key, Value: value, Exclude: exclude})
	}
	return attributes, nil
}
