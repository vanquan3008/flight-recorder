package normalize

import (
	"reflect"
	"strings"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize/normalizetest"
)

const repairAt = uint64(1791507600123456789)

func textValue(text string) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: text}}
}

func mapValue(values ...*commonpb.KeyValue) *commonpb.AnyValue {
	return &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{Values: values}}}
}

func repairedLog(t *testing.T, normalizer *Normalizer, record *logspb.LogRecord) telemetry.Event {
	t.Helper()
	record.TimeUnixNano = repairAt
	event, err := normalizer.logOf(serviceResource(), "", nil, "", record)
	if err != nil {
		t.Fatalf("log was rejected: %v", err)
	}
	return event
}

func TestOversizedLogTextIsCutAndMarked(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.MaxAttributeValueBytes, configuration.MaxLogBodyBytes = 64, 128
	normalizer := New(configuration)
	long := strings.Repeat("é", 200)
	for name, record := range map[string]*logspb.LogRecord{
		"text":       {Body: textValue(long), Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("sql", long)}},
		"structured": {Body: mapValue(normalizetest.StringKeyValue("message", long)), Attributes: []*commonpb.KeyValue{{Key: "sql", Value: mapValue(normalizetest.StringKeyValue("q", long))}}},
		"bytes":      {Attributes: []*commonpb.KeyValue{{Key: "sql", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_BytesValue{BytesValue: []byte(long)}}}}, Body: textValue(long)},
	} {
		event := repairedLog(t, normalizer, record)
		for field, limit := range map[any]int{event.LogBody: 128, event.RecordAttributes["sql"]: 64, event.Attributes["sql"]: 64} {
			text, isText := field.(string)
			if !isText || encodedLength(text) > limit || strings.Count(text, truncationMarker) != 1 || !strings.HasSuffix(text, truncationMarker) {
				t.Errorf("%s: stored %#v, want text within %d bytes ending in one marker", name, field, limit)
			}
		}
	}
}

func TestLogsCutToTheSameTextKeepTheirOwnIDs(t *testing.T) {
	normalizer := New(normalizetest.Config())
	body := func(ending string) *logspb.LogRecord {
		return &logspb.LogRecord{Body: textValue(strings.Repeat("x", 4096) + ending)}
	}
	first, retry, other := repairedLog(t, normalizer, body("a")), repairedLog(t, normalizer, body("a")), repairedLog(t, normalizer, body("b"))
	if first.LogBody != other.LogBody || first.ID != retry.ID || first.ID == other.ID {
		t.Fatalf("IDs: first=%s retry=%s other=%s", first.ID, retry.ID, other.ID)
	}
}

func TestLogSecretsAreMaskedBeforeTheCut(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.ScrubFreeText = true
	configuration.MaxAttributeValueBytes, configuration.MaxLogBodyBytes = 64, 64
	// The token crosses the limit; cut first, its beginning would no longer look like a token.
	text := strings.Repeat("x", 38) + " ghp_" + strings.Repeat("A1b2", 9)
	event := repairedLog(t, New(configuration), &logspb.LogRecord{Body: textValue(text), Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("note", text)}})
	for _, stored := range []any{event.LogBody, event.RecordAttributes["note"]} {
		if strings.Contains(stored.(string), "ghp_") {
			t.Errorf("part of a token was stored: %q", stored)
		}
	}
}

func TestNULCharactersAreDroppedFromLogs(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.ScrubFreeText = true
	event := repairedLog(t, New(configuration), &logspb.LogRecord{
		Body: textValue("pass\x00word=hunter2 done"), SeverityText: "ERR\x00OR", EventName: "job\x00.failed",
		Attributes: []*commonpb.KeyValue{
			normalizetest.StringKeyValue("no\x00te", "a\x00b"), normalizetest.StringKeyValue("pass\x00word", "hunter2"),
			{Key: "nested", Value: mapValue(normalizetest.StringKeyValue("sec\x00ret", "hunter2"))},
			normalizetest.StringKeyValue(exceptionMessage, "bo\x00om"), normalizetest.StringKeyValue(exceptionStack, "at \x00main"),
		},
	})
	want := map[string]any{"note": "ab", "password": redacted, "nested": map[string]any{"secret": redacted}, exceptionMessage: "boom", exceptionStack: "at main"}
	if !reflect.DeepEqual(event.RecordAttributes, want) {
		t.Errorf("attributes = %#v, want %#v", event.RecordAttributes, want)
	}
	if event.LogBody != "password="+redacted+" done" || event.Severity != "ERROR" || event.LogEventName != "job.failed" || event.ErrorMessage != "boom" || event.Stacktrace != "at main" {
		t.Errorf("event = %+v", event)
	}
}

func TestLogScopeIsRepaired(t *testing.T) {
	scope := &commonpb.InstrumentationScope{Name: "li\x00b", Version: strings.Repeat("9", 2000)}
	event, err := New(normalizetest.Config()).logOf(serviceResource(), "", scope, "", &logspb.LogRecord{TimeUnixNano: repairAt})
	if err != nil || event.ScopeName != "lib" || !strings.HasSuffix(event.ScopeVersion, truncationMarker) || scope.GetName() != "li\x00b" {
		t.Fatalf("scope = %q %q, %v", event.ScopeName, event.ScopeVersion, err)
	}
}

func TestRecordsWithoutAServiceAreNamedUnknown(t *testing.T) {
	for name, resource := range map[string]*resourcepb.Resource{
		"no resource": nil,
		"blank":       {Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", " ")}},
		"not text":    {Attributes: []*commonpb.KeyValue{normalizetest.IntKeyValue("service.name", 7)}},
	} {
		event, err := New(normalizetest.Config()).logOf(resource, "", nil, "", &logspb.LogRecord{TimeUnixNano: repairAt, Body: textValue("hello")})
		if err != nil || event.ServiceName != unknownService {
			t.Errorf("%s: service = %q, %v", name, event.ServiceName, err)
		}
		span, err := New(normalizetest.Config()).spanOf(resource, "", nil, "", exceptionSpan())
		if err != nil || span.ServiceName != unknownService {
			t.Errorf("%s: span service = %q, %v", name, span.ServiceName, err)
		}
	}
}
