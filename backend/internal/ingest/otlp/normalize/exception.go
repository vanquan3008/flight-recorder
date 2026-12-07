package normalize

import (
	"encoding/json"
	"unicode/utf8"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
)

const (
	exceptionEventName = "exception"
	exceptionType      = "exception.type"
	exceptionMessage   = "exception.message"
	exceptionStack     = "exception.stacktrace"
	exceptionEscaped   = "exception.escaped"
)

const truncationMarker = "…[truncated]"

// Over the limit, these are cut instead of rejecting the record.
var truncatedKeys = map[string]struct{}{exceptionMessage: {}, exceptionStack: {}}

type exception struct {
	errorType  string
	message    string
	stacktrace string
}

// described reports whether the exception says enough to make its record an exception event.
func (failure exception) described() bool {
	return failure.errorType != "" || failure.message != ""
}

func (builder *attributeBuilder) truncatedText(key string, value *commonpb.AnyValue) (string, bool, error) {
	if _, truncated := truncatedKeys[key]; !truncated {
		return "", false, nil
	}
	text, isText := value.GetValue().(*commonpb.AnyValue_StringValue)
	if !isText {
		return "", false, nil
	}
	if containsNUL(text.StringValue) {
		return "", false, errNULText
	}
	return truncateEncoded(builder.normalizer.scrub(text.StringValue), builder.normalizer.configuration.MaxAttributeValueBytes), true, nil
}

// spanException picks the last escaped exception event, otherwise the last one. Without any such
// event, exception keys set on the span itself describe it.
func (normalizer *Normalizer) spanException(span *tracepb.Span) exception {
	var chosen *tracepb.Span_Event
	for _, event := range span.GetEvents() {
		if event.GetName() != exceptionEventName {
			continue
		}
		if chosen == nil || !escaped(chosen) || escaped(event) {
			chosen = event
		}
	}
	if chosen == nil {
		return normalizer.exceptionFrom(span.GetAttributes())
	}
	return normalizer.exceptionFrom(chosen.GetAttributes())
}

func escaped(event *tracepb.Span_Event) bool {
	for _, attribute := range event.GetAttributes() {
		if attribute.GetKey() == exceptionEscaped {
			return attribute.GetValue().GetBoolValue()
		}
	}
	return false
}

// exceptionFrom expects validated attributes (no NUL). The stack trace gets
// the log body limit and is dropped when redacted.
func (normalizer *Normalizer) exceptionFrom(attributes []*commonpb.KeyValue) exception {
	var found exception
	seen := make(map[string]bool, 3)
	for _, attribute := range attributes {
		key := attribute.GetKey()
		text, isText := attribute.GetValue().GetValue().(*commonpb.AnyValue_StringValue)
		if seen[key] || !isText {
			continue
		}
		var target *string
		limit := normalizer.configuration.MaxAttributeValueBytes
		switch key {
		case exceptionType:
			target = &found.errorType
		case exceptionMessage:
			target = &found.message
		case exceptionStack:
			target, limit = &found.stacktrace, normalizer.configuration.MaxLogBodyBytes
		default:
			continue
		}
		seen[key] = true
		switch {
		case normalizer.redacts(key) && key == exceptionStack:
			// Dropped: a masked stack trace would group unrelated failures together.
		case normalizer.redacts(key):
			*target = redacted
		default:
			*target = truncateText(normalizer.scrub(text.StringValue), limit)
		}
	}
	return found
}

func truncateText(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	end := max(limit-len(truncationMarker), 0)
	for end > 0 && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end] + truncationMarker
}

// truncateEncoded limits the JSON-encoded length, which escapes make longer.
func truncateEncoded(value string, limit int) string {
	if encodedLength(value) <= limit {
		return value
	}
	if encodedLength(truncationMarker) > limit {
		return ""
	}
	low, high := 0, len(value)
	for low < high {
		middle := (low + high + 1) / 2
		end := middle
		for end > 0 && end < len(value) && !utf8.RuneStart(value[end]) {
			end--
		}
		if encodedLength(value[:end]+truncationMarker) <= limit {
			low = middle
		} else {
			high = middle - 1
		}
	}
	end := low
	for end > 0 && end < len(value) && !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end] + truncationMarker
}

func encodedLength(value string) int {
	encoded, _ := json.Marshal(value)
	return len(encoded)
}
