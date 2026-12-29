package normalize

import (
	"errors"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

const maxSignedNanoseconds = uint64(1<<63 - 1)

// Normalizer turns OTLP export requests into TracePilot telemetry for one project and environment.
type Normalizer struct {
	configuration config.IngestionConfig
	redactedKeys  map[string]struct{}
	repairs       *repairs // Set only while normalizing a log or span.
}

// New builds a scope-configured normalizer with redacted keys.
func New(configuration config.IngestionConfig) *Normalizer {
	if configuration.MaxLogBodyBytes <= 0 {
		configuration.MaxLogBodyBytes = configuration.MaxAttributeValueBytes
	}
	var redactedKeys map[string]struct{}
	if len(configuration.RedactedKeys) > 0 {
		redactedKeys = make(map[string]struct{}, len(configuration.RedactedKeys))
		for _, key := range configuration.RedactedKeys {
			redactedKeys[strings.ToLower(strings.TrimSpace(key))] = struct{}{}
		}
	}
	return &Normalizer{configuration: configuration, redactedKeys: redactedKeys}
}

// Traces normalizes every span of the request and counts the ones it rejected.
func (normalizer *Normalizer) Traces(resourceSpans []*tracepb.ResourceSpans) ([]telemetry.Event, int) {
	events := make([]telemetry.Event, 0)
	rejected := 0
	sequence := 0
	for _, resourceGroup := range resourceSpans {
		for _, scopeGroup := range resourceGroup.GetScopeSpans() {
			origin, originError := normalizer.source(resourceGroup.GetResource(), resourceGroup.GetSchemaUrl(), scopeGroup.GetScope(), scopeGroup.GetSchemaUrl())
			for _, span := range scopeGroup.GetSpans() {
				sequence++
				if originError != nil || sequence > normalizer.configuration.MaxRecordsPerRequest {
					rejected++
					continue
				}
				event, normalizeError := normalizer.span(origin, span)
				if normalizeError != nil {
					rejected++
					continue
				}
				events = append(events, event)
			}
		}
	}
	return events, rejected
}

// Logs normalizes every log record of the request and counts the ones it rejected, reporting the
// reason for each to onReject when it is not nil.
func (normalizer *Normalizer) Logs(resourceLogs []*logspb.ResourceLogs, onReject func(reason string)) ([]telemetry.Event, int) {
	events := make([]telemetry.Event, 0)
	rejected := 0
	reject := func(reason string) {
		rejected++
		if onReject != nil {
			onReject(reason)
		}
	}
	sequence := 0
	for _, resourceGroup := range resourceLogs {
		for _, scopeGroup := range resourceGroup.GetScopeLogs() {
			origin, originError := normalizer.logSource(resourceGroup.GetResource(), resourceGroup.GetSchemaUrl(), scopeGroup.GetScope(), scopeGroup.GetSchemaUrl())
			for _, record := range scopeGroup.GetLogRecords() {
				sequence++
				if sequence > normalizer.configuration.MaxRecordsPerRequest {
					reject("record_limit")
					continue
				}
				if originError != nil {
					reject("validation")
					continue
				}
				event, normalizeError := normalizer.logRecord(origin, record)
				if normalizeError != nil {
					reject("validation")
					continue
				}
				events = append(events, event)
			}
		}
	}
	return events, rejected
}

func (normalizer *Normalizer) attributeValues(attributes []*commonpb.KeyValue) (map[string]any, error) {
	builder := newAttributeBuilder(normalizer)
	if addError := builder.addAll(attributes); addError != nil {
		return nil, addError
	}
	return builder.values, nil
}

// unixNanos returns the zero time for an unset or unrepresentable timestamp.
func unixNanos(value uint64) time.Time {
	if value == 0 || value > maxSignedNanoseconds {
		return time.Time{}
	}
	return time.Unix(0, int64(value)).UTC()
}

// usageCounters are OpenTelemetry GenAI counters whose names contain "token"
// but whose values are counts, not credentials.
var usageCounters = map[string]struct{}{
	"gen_ai.usage.input_tokens":  {},
	"gen_ai.usage.output_tokens": {},
}

// usageCounter keeps a GenAI usage counter that the built-in "token" pattern
// would otherwise mask. Only an exact top-level key with a nonnegative integer
// qualifies, and a configured redaction still wins. Anything else falls through
// to redacts and is masked.
func (normalizer *Normalizer) usageCounter(key string, value *commonpb.AnyValue) (int64, bool) {
	if _, counter := usageCounters[key]; !counter {
		return 0, false
	}
	if _, configured := normalizer.redactedKeys[strings.ToLower(key)]; configured {
		return 0, false
	}
	integer, isInteger := value.GetValue().(*commonpb.AnyValue_IntValue)
	if !isInteger || integer.IntValue < 0 {
		return 0, false
	}
	return integer.IntValue, true
}

// sensitiveKeyPatterns are matched anywhere in an attribute key.
var sensitiveKeyPatterns = append([]string{
	"api/key", "access/key", "private/key",
	"credit_card", "credit.card", "credit-card", "credit/card",
}, sensitiveWords...)

// redacts matches built-in patterns anywhere in the key. GenAI usage counters
// are exempted earlier by usageCounter.
func (normalizer *Normalizer) redacts(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	if _, found := normalizer.redactedKeys[normalized]; found {
		return true
	}
	return containsAny(normalized, sensitiveKeyPatterns)
}

func (normalizer *Normalizer) validateText(values ...string) error {
	for _, value := range values {
		if len(value) > normalizer.configuration.MaxAttributeValueBytes {
			return errors.New("record text exceeds limit")
		}
		if containsNUL(value) {
			return errNULText
		}
	}
	return nil
}

// errNULText rejects one record up front: PostgreSQL text and jsonb cannot hold
// U+0000, and a stored batch containing it would fail for every record in it.
var errNULText = errors.New("record text contains a NUL character")

func containsNUL(value string) bool {
	return strings.IndexByte(value, 0) >= 0
}

func spanStatus(span *tracepb.Span) string {
	return strings.TrimPrefix(span.GetStatus().GetCode().String(), "STATUS_CODE_")
}

var requestIDKeys = []string{"http.request.header.x-request-id", "http.request.header.x_request_id", "request.id"}

func requestID(attributes map[string]any) string {
	return stringAttribute(attributes, requestIDKeys...)
}

func stringAttribute(attributes map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, found := attributes[key]; found {
			if text, valid := value.(string); valid {
				return text
			}
		}
	}
	return ""
}

// httpStatusAttribute reads the first present key. A value that is no HTTP status is left as an
// attribute only.
func httpStatusAttribute(attributes map[string]any, keys ...string) int {
	for _, key := range keys {
		if value, found := attributes[key]; found {
			if status, isInteger := value.(int64); isInteger && status >= 100 && status <= 599 {
				return int(status)
			}
			return 0
		}
	}
	return 0
}

// validIdentifier rejects all-zero IDs, as W3C Trace Context requires.
func validIdentifier(value []byte, size int, optional bool) bool {
	if len(value) == 0 {
		return optional
	}
	if len(value) != size {
		return false
	}
	for _, part := range value {
		if part != 0 {
			return true
		}
	}
	return false
}

func isErrorSeverity(values ...string) bool {
	for _, value := range values {
		normalized := strings.ToUpper(value)
		if strings.Contains(normalized, "ERROR") || strings.Contains(normalized, "FATAL") {
			return true
		}
	}
	return false
}
