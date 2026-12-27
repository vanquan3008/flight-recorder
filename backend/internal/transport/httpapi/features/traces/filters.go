package traces

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

const (
	// maxAttributes bounds the attribute filters of one search.
	maxAttributes = 5
	// maxAttributeLength bounds the key and the value of an attribute filter.
	maxAttributeLength = 1024
)

func parseFilter(request *http.Request) (query.TraceFilter, render.PageCursor, error) {
	values := request.URL.Query()
	limit, parseError := render.ParsePageSize(values.Get("limit"))
	if parseError != nil {
		return query.TraceFilter{}, render.PageCursor{}, parseError
	}
	from, to, parseError := render.ParseTimeRange(values)
	if parseError != nil {
		return query.TraceFilter{}, render.PageCursor{}, parseError
	}
	minimumDuration, parseError := render.ParseDurationNanos(values.Get("minDuration"))
	if parseError != nil {
		return query.TraceFilter{}, render.PageCursor{}, parseError
	}
	maximumDuration, parseError := render.ParseDurationNanos(values.Get("maxDuration"))
	if parseError != nil {
		return query.TraceFilter{}, render.PageCursor{}, parseError
	}
	if minimumDuration != nil && maximumDuration != nil && *minimumDuration > *maximumDuration {
		return query.TraceFilter{}, render.PageCursor{}, errors.New("minDuration must not exceed maxDuration")
	}
	cursor, parseError := render.ParsePageCursor(values.Get("cursor"), render.ValidTraceID)
	if parseError != nil {
		return query.TraceFilter{}, render.PageCursor{}, parseError
	}
	cursor.ID = strings.ToLower(cursor.ID)
	traceID, parseError := render.QueryTraceID(values)
	if parseError != nil {
		return query.TraceFilter{}, render.PageCursor{}, parseError
	}
	status, parseError := parseStatus(values.Get("status"))
	if parseError != nil {
		return query.TraceFilter{}, render.PageCursor{}, parseError
	}
	attributes, parseError := parseAttributes(values["attribute"])
	if parseError != nil {
		return query.TraceFilter{}, render.PageCursor{}, parseError
	}
	return query.TraceFilter{Service: values.Get("service"), Operation: values.Get("operation"), Status: status, Attributes: attributes, TraceID: traceID,
		From: from, To: to, MinDurationNs: minimumDuration, MaxDurationNs: maximumDuration, Limit: limit}, cursor, nil
}

// parseStatus accepts OK or ERROR in any case, or nothing.
func parseStatus(value string) (string, error) {
	switch status := strings.ToUpper(strings.TrimSpace(value)); status {
	case "", query.TraceStatusOK, query.TraceStatusError:
		return status, nil
	default:
		return "", errors.New("status must be OK or ERROR")
	}
}

// parseAttributes reads attribute=key=value filters; the first "=" separates the key from the value.
func parseAttributes(values []string) ([]query.Attribute, error) {
	if len(values) > maxAttributes {
		return nil, fmt.Errorf("at most %d attribute filters are allowed", maxAttributes)
	}
	attributes := make([]query.Attribute, 0, len(values))
	for _, value := range values {
		key, expected, found := strings.Cut(value, "=")
		key = strings.TrimSpace(key)
		if !found || key == "" || expected == "" {
			return nil, fmt.Errorf("attribute %q must be key=value", value)
		}
		if len(key) > maxAttributeLength || len(expected) > maxAttributeLength {
			return nil, fmt.Errorf("attribute keys and values must be at most %d bytes", maxAttributeLength)
		}
		attributes = append(attributes, query.Attribute{Key: key, Value: expected})
	}
	return attributes, nil
}
