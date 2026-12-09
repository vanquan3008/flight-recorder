package telemetry

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
)

// These rules classify spans and derive their endpoint, request failure, and
// dependency. Protocol classification reads only the span's own attributes.

const (
	spanKindServer = 2
	spanKindClient = 3
)

var (
	databaseSystemKeys  = []string{"db.system.name", "db.system"}
	messagingSystemKeys = []string{"messaging.system"}
)

// SpanType classifies the operation independently of the transport span kind:
// SERVER and CLIENT can also describe non-HTTP operations.
func SpanType(attributes map[string]any, kind int32) EventType {
	switch {
	case firstAttributeText(attributes, "exception.type", "exception.message") != "":
		return EventException
	case firstAttributeText(attributes, databaseSystemKeys...) != "":
		return EventDatabase
	case firstAttributeText(attributes, "rpc.system", "rpc.system.name", "rpc.method") != "":
		return EventRPC
	case firstAttributeText(attributes, messagingSystemKeys...) != "":
		return EventMessage
	case firstAttributeText(attributes, "http.request.method", "http.method", "http.route", "http.response.status_code", "http.status_code") != "":
		switch kind {
		case spanKindServer:
			return EventHTTPServer
		case spanKindClient:
			return EventHTTPClient
		}
	}
	return EventCustom
}

func SpanEndpoint(attributes map[string]any, name string) string {
	if route := attributeText(attributes, "http.route"); route != "" {
		method := firstAttributeText(attributes, "http.request.method", "http.method")
		return joinNonEmpty(" ", method, route)
	}
	if method := attributeText(attributes, "rpc.method"); method != "" {
		return joinNonEmpty("/", attributeText(attributes, "rpc.service"), method)
	}
	if name != "" {
		return name
	}
	return "(unnamed)"
}

func SpanRequestFailed(status string, attributes map[string]any) bool {
	if status == "ERROR" {
		return true
	}
	code := firstAttributeText(attributes, "http.response.status_code", "http.status_code")
	return len(code) == 3 && code[0] == '5' && isDigit(code[1]) && isDigit(code[2])
}

func SpanDependency(attributes map[string]any, kind int32) (dependencyType, dependencyName string) {
	switch {
	case firstAttributeText(attributes, databaseSystemKeys...) != "":
		return "database", firstAttributeText(attributes, "db.namespace", "db.name", "server.address", "db.system.name", "db.system")
	case firstAttributeText(attributes, messagingSystemKeys...) != "":
		return "queue", firstAttributeText(attributes, "messaging.destination.name", "messaging.destination", "messaging.system")
	case kind == spanKindClient:
		return "external", externalName(attributes)
	default:
		return "", ""
	}
}

// externalName names a called system by its service or host. A full URL would make a system of every path.
func externalName(attributes map[string]any) string {
	if name := firstAttributeText(attributes, "peer.service", "server.address"); name != "" {
		return name
	}
	if target, err := url.Parse("//" + attributeText(attributes, "http.host")); err == nil && target.Hostname() != "" {
		return target.Hostname()
	}
	if target, err := url.Parse(attributeText(attributes, "url.full")); err == nil {
		return target.Hostname()
	}
	return ""
}

// attributeText reads a value as text: strings as is, primitives via strconv, others as JSON.
func attributeText(attributes map[string]any, key string) string {
	value, found := attributes[key]
	if !found || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case int32:
		return strconv.FormatInt(int64(typed), 10)
	case int64:
		return strconv.FormatInt(typed, 10)
	case uint:
		return strconv.FormatUint(uint64(typed), 10)
	case uint32:
		return strconv.FormatUint(uint64(typed), 10)
	case uint64:
		return strconv.FormatUint(typed, 10)
	case bool:
		return strconv.FormatBool(typed)
	default:
		encoded, err := json.Marshal(value)
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}

func firstAttributeText(attributes map[string]any, keys ...string) string {
	for _, key := range keys {
		if text := attributeText(attributes, key); text != "" {
			return text
		}
	}
	return ""
}

func joinNonEmpty(separator string, values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, separator)
}

func isDigit(character byte) bool { return character >= '0' && character <= '9' }
