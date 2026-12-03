package telemetry

import (
	"encoding/json"
	"strings"
)

// These rules classify spans and derive their endpoint, request failure, and
// dependency. Protocol classification reads only the span's own attributes.

const spanKindClient = 3

// SpanType classifies the operation independently of the transport span kind:
// SERVER and CLIENT can also describe non-HTTP operations.
func SpanType(attributes map[string]any, kind int32) EventType {
	switch {
	case firstAttributeText(attributes, "exception.type", "exception.message") != "":
		return EventException
	case firstAttributeText(attributes, "db.system.name", "db.system") != "":
		return EventDatabase
	case firstAttributeText(attributes, "rpc.system", "rpc.system.name", "rpc.method") != "":
		return EventRPC
	case firstAttributeText(attributes, "messaging.system") != "":
		return EventMessage
	case firstAttributeText(attributes, "http.request.method", "http.method", "http.route", "http.response.status_code", "http.status_code") != "":
		switch kind {
		case 2:
			return EventHTTPServer
		case spanKindClient:
			return EventHTTPClient
		}
	}
	return EventCustom
}

func SpanEndpoint(attributes map[string]any, name string) string {
	if route := attributeText(attributes, "http.route"); route != "" {
		method := attributeText(attributes, "http.request.method")
		if method == "" {
			method = attributeText(attributes, "http.method")
		}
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
	code := attributeText(attributes, "http.response.status_code")
	if code == "" {
		code = attributeText(attributes, "http.status_code")
	}
	return len(code) == 3 && code[0] == '5' && isDigit(code[1]) && isDigit(code[2])
}

func SpanDependency(attributes map[string]any, kind int32) (dependencyType, dependencyName string) {
	database := firstAttributeText(attributes, "db.system.name", "db.system") != ""
	messaging := firstAttributeText(attributes, "messaging.system") != ""
	switch {
	case database:
		return "database", firstAttributeText(attributes, "db.namespace", "db.name", "server.address", "db.system.name", "db.system")
	case messaging:
		return "queue", firstAttributeText(attributes, "messaging.destination.name", "messaging.destination", "messaging.system")
	case kind == spanKindClient:
		return "external", firstAttributeText(attributes, "peer.service", "server.address", "http.host", "url.full")
	default:
		return "", ""
	}
}

// attributeText reads a value as text: strings as is, others as JSON.
func attributeText(attributes map[string]any, key string) string {
	value, found := attributes[key]
	if !found || value == nil {
		return ""
	}
	if text, isText := value.(string); isText {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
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
