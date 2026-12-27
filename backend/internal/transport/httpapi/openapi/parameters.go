package openapi

import (
	"slices"
	"strings"
)

// MaxTraceSpansPerPage bounds one page of a trace's spans.
const MaxTraceSpansPerPage = 500

const (
	maxPageSize = 100

	// Header and cookie names the API reads.
	HeaderProjectID   = "X-Project-ID"
	HeaderEnvironment = "X-Environment"
	HeaderRefresh     = "X-TracePilot-Refresh"
	CookieRefresh     = "tp_refresh"
)

func queryParameter(name, description string, schema map[string]any) map[string]any {
	parameter := map[string]any{"name": name, "in": "query", "schema": schema}
	if description != "" {
		parameter["description"] = description
	}
	return parameter
}

func stringSchema() map[string]any { return map[string]any{"type": "string"} }

func dateTimeSchema() map[string]any { return map[string]any{"type": "string", "format": "date-time"} }

// parameterComponents are the reusable parameters routes refer to by name.
// Each function returns a fresh map so callers cannot change the shared definition.
var parameterComponents = map[string]func() map[string]any{
	"Limit": func() map[string]any {
		return queryParameter("limit", "Items per page.", map[string]any{"type": "integer", "minimum": 1, "maximum": maxPageSize, "default": 50})
	},
	"Cursor": func() map[string]any {
		return queryParameter("cursor", "Opaque next_cursor from the previous page.", stringSchema())
	},
	"SpanLimit": func() map[string]any {
		return queryParameter("limit", "Spans per page; next_cursor is present while more follow.", map[string]any{"type": "integer", "minimum": 1, "maximum": MaxTraceSpansPerPage, "default": MaxTraceSpansPerPage})
	},
	"From": func() map[string]any {
		return queryParameter("from", "Start of the time window (RFC 3339).", dateTimeSchema())
	},
	"To": func() map[string]any {
		return queryParameter("to", "End of the time window (RFC 3339).", dateTimeSchema())
	},
	"TraceListFrom": func() map[string]any {
		return queryParameter("from", "Start of the window. When omitted without traceId, the list covers the hour before to, the page cursor, or now.", dateTimeSchema())
	},
	"LogListFrom": func() map[string]any {
		return queryParameter("from", "Start of the window. When omitted without traceId, the list covers the hour before to, the page cursor, or now.", dateTimeSchema())
	},
	"Service":   func() map[string]any { return queryParameter("service", "Service name.", stringSchema()) },
	"Operation": func() map[string]any { return queryParameter("operation", "Span operation name.", stringSchema()) },
	"Status":    func() map[string]any { return queryParameter("status", "Status filter.", stringSchema()) },
	"TraceStatus": func() map[string]any {
		return queryParameter("status", "OK for traces without a failed span, ERROR for traces with one. A span fails with an ERROR status or an HTTP 5xx response.",
			map[string]any{"type": "string", "enum": []string{"OK", "ERROR"}})
	},
	"TraceAttribute": func() map[string]any {
		return queryParameter("attribute", "key=value a matching span must carry, as a span or resource attribute. Repeat for up to 5; all must match.",
			map[string]any{"type": "array", "maxItems": 5, "items": map[string]any{"type": "string", "example": "http.route=/checkout"}})
	},
	"Severity": func() map[string]any { return queryParameter("severity", "Severity filter.", stringSchema()) },
	"LogSeverity": func() map[string]any {
		return queryParameter("severity", "Severity group: TRACE, DEBUG, INFO, WARN, ERROR or FATAL (case-insensitive; numbered levels and INFORMATION/WARNING are aliases). OTLP severity_number takes precedence over text; unspecified numbers fall back to normalized text. Custom text is matched case-insensitively. Raw exporter text is preserved.", stringSchema())
	},
	"TraceID": func() map[string]any {
		return queryParameter("traceId", "Trace ID (32 hex characters).", stringSchema())
	},
	"SpanID": func() map[string]any { return queryParameter("spanId", "Span ID (16 hex characters).", stringSchema()) },
	"Search": func() map[string]any {
		return queryParameter("search", "Text to find in the log body.", stringSchema())
	},
	"Attribute": func() map[string]any {
		return queryParameter("attr", "Log or resource attribute as key=value, or key!=value to exclude the value. Repeat it to combine up to 10 filters; a log must match them all.",
			map[string]any{"type": "array", "maxItems": 10, "items": map[string]any{"type": "string", "example": "http.route=/checkout"}})
	},
	"Metric": func() map[string]any { return queryParameter("metric", "Metric name.", stringSchema()) },
	"Endpoint": func() map[string]any {
		return queryParameter("endpoint", "HTTP endpoint (method and route).", stringSchema())
	},
	"MinDuration": func() map[string]any {
		return queryParameter("minDuration", "Shortest span duration, for example 250ms.", map[string]any{"type": "string", "example": "250ms"})
	},
	"MaxDuration": func() map[string]any {
		return queryParameter("maxDuration", "Longest span duration, for example 5s.", map[string]any{"type": "string", "example": "5s"})
	},
	"Assignee": func() map[string]any {
		return queryParameter("assignee", "me, none, or the ID of the user who owns the incident.", stringSchema())
	},
	"ExportLimit": func() map[string]any {
		return queryParameter("limit", "Most rows to export. A file with exactly this many rows may be cut short.", map[string]any{"type": "integer", "minimum": 1, "maximum": 50000, "default": 10000})
	},
	"ExportFormat": func() map[string]any {
		return queryParameter("format", "File format.", map[string]any{"type": "string", "enum": []string{"ndjson", "csv"}, "default": "ndjson"})
	},
	"AuditAction": func() map[string]any {
		return queryParameter("action", "Action, or the start of one: session. matches every sign-in entry.", map[string]any{"type": "string", "example": "ingest_token."})
	},
	"AuditActor": func() map[string]any {
		return queryParameter("actor", "ID of the user who acted.", map[string]any{"type": "string", "format": "uuid"})
	},
	"ProjectHeader": func() map[string]any {
		return map[string]any{"name": HeaderProjectID, "in": "header", "required": true, "description": "Project ID or slug the request reads or changes.", "schema": stringSchema()}
	},
	"ReplayIdempotencyHeader": func() map[string]any {
		return map[string]any{"name": "Idempotency-Key", "in": "header", "description": "Required for POST/PUT/PATCH replay methods. Reuse the same key and command after a timeout; a changed command returns 409. GET/HEAD can fall back to X-Request-ID.", "schema": map[string]any{"type": "string", "minLength": 1, "maxLength": 128, "pattern": "^[A-Za-z0-9._:-]+$"}}
	},
	"EnvironmentHeader": func() map[string]any {
		return map[string]any{"name": HeaderEnvironment, "in": "header", "description": "Environment name; defaults to the project's first environment.", "schema": stringSchema()}
	},
	"RefreshHeader": func() map[string]any {
		return map[string]any{"name": HeaderRefresh, "in": "header", "required": true, "description": "Any non-empty value. Proves the request comes from the console, so the refresh cookie cannot be used cross-site.", "schema": map[string]any{"type": "string", "example": "1"}}
	},
	"RefreshCookie": func() map[string]any {
		return map[string]any{"name": CookieRefresh, "in": "cookie", "description": "HttpOnly refresh token set by sign-in and refresh.", "schema": stringSchema()}
	},
}

// HasParameter reports whether name is a reusable parameter.
func HasParameter(name string) bool {
	_, ok := parameterComponents[name]
	return ok
}

func parametersComponent() map[string]any {
	components := make(map[string]any, len(parameterComponents))
	for name, build := range parameterComponents {
		components[name] = build()
	}
	return components
}

// pathParameters documents each {name} segment of a path. IDs other than trace IDs are UUIDs.
func pathParameters(path string) []map[string]any {
	parameters := []map[string]any{}
	for segment := range strings.SplitSeq(path, "/") {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(segment, "{"), "}")
		schema := stringSchema()
		if strings.HasSuffix(name, "ID") && name != "traceID" {
			schema["format"] = "uuid"
		}
		parameters = append(parameters, map[string]any{"name": name, "in": "path", "required": true, "schema": schema})
	}
	return parameters
}

// RouteParameters returns a route's path parameters followed by references to its header and query parameters.
// Unknown names are skipped; tests in the router check that every declared name exists.
func RouteParameters(route Route) []map[string]any {
	parameters := pathParameters(route.Path)
	for _, name := range slices.Concat(route.Headers, route.Query) {
		if HasParameter(name) {
			parameters = append(parameters, ref("parameters", name))
		}
	}
	return parameters
}
