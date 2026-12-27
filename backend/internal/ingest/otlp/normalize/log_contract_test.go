package normalize

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize/normalizetest"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
)

func TestLogBodyHasItsOwnLimitAndAttributesStayBounded(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.MaxLogBodyBytes = 64 << 10
	normalizer := New(configuration)
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", "api")}}
	record := &logspb.LogRecord{TimeUnixNano: uint64(time.Now().UnixNano()), Body: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: strings.Repeat("x", 8<<10)}}}
	if event, err := normalizer.logOf(resource, "", nil, "", record); err != nil || len(event.LogBody.(string)) != 8<<10 {
		t.Fatalf("large body rejected: %v", err)
	}
	record.Attributes = []*commonpb.KeyValue{normalizetest.StringKeyValue("large", strings.Repeat("x", 8<<10))}
	if event, err := normalizer.logOf(resource, "", nil, "", record); err != nil || encodedLength(event.RecordAttributes["large"].(string)) > configuration.MaxAttributeValueBytes {
		t.Fatalf("attribute limit was raised with body limit: %v", err)
	}
	record.Attributes = nil
	record.Body = &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: strings.Repeat("x", 65<<10)}}
	if event, err := normalizer.logOf(resource, "", nil, "", record); err != nil || encodedLength(event.LogBody.(string)) > configuration.MaxLogBodyBytes {
		t.Fatalf("oversized body was not cut to its limit: %v", err)
	}
}

func TestLogRejectionReasonsDistinguishLimitsFromInvalidContent(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.MaxRecordsPerRequest = 1
	reasons := []string{}
	records := []*logspb.LogRecord{
		{}, {},
	}
	_, rejected := New(configuration).Logs([]*logspb.ResourceLogs{{ScopeLogs: []*logspb.ScopeLogs{{LogRecords: records}}}}, func(reason string) { reasons = append(reasons, reason) })
	if rejected != 2 || !reflect.DeepEqual(reasons, []string{"validation", "record_limit"}) {
		t.Fatalf("rejected=%d, reasons=%v", rejected, reasons)
	}
}

func TestErrorLogMessageDescribesItsBody(t *testing.T) {
	structured := &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{
		Values: []*commonpb.KeyValue{normalizetest.StringKeyValue("message", "job failed")},
	}}}
	for name, test := range map[string]struct {
		body *commonpb.AnyValue
		want string
	}{
		"no body":    {nil, ""},
		"text":       {&commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "job failed"}}, "job failed"},
		"structured": {structured, `{"message":"job failed"}`},
	} {
		record := &logspb.LogRecord{TimeUnixNano: uint64(time.Now().UnixNano()), SeverityText: "ERROR", Body: test.body}
		event, err := New(normalizetest.Config()).logOf(serviceResource(), "", nil, "", record)
		if err != nil || event.ErrorMessage != test.want {
			t.Errorf("%s: error message = %q, %v; want %q", name, event.ErrorMessage, err, test.want)
		}
	}
}

func TestLogIDsIncludeEnvironment(t *testing.T) {
	configuration := normalizetest.Config()
	first := New(configuration)
	configuration.EnvironmentID = "01900000-0000-7000-8000-000000000003"
	second := New(configuration)
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", "worker")}}
	const timestamp = uint64(1791507600123456789)
	record := &logspb.LogRecord{TimeUnixNano: timestamp}
	firstLog, err := first.logOf(resource, "", nil, "", record)
	if err != nil {
		t.Fatal(err)
	}
	if firstLog.EnvironmentID != normalizetest.Config().EnvironmentID {
		t.Fatalf("log environment ID = %q", firstLog.EnvironmentID)
	}
	secondLog, err := second.logOf(resource, "", nil, "", record)
	if err != nil {
		t.Fatal(err)
	}
	if firstLog.ID == secondLog.ID {
		t.Fatal("logs in different environments received the same primary key")
	}
}

func TestLogIdentityPreservesNanosecondsAndRetries(t *testing.T) {
	normalizer := New(normalizetest.Config())
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", "worker")}}
	at := time.Date(2026, 11, 16, 12, 0, 0, 123100000, time.UTC)
	record := &logspb.LogRecord{TimeUnixNano: uint64(at.UnixNano()), Body: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "job completed"}}}
	first, err := normalizer.logOf(resource, "", nil, "", record)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := normalizer.logOf(resource, "", nil, "", record)
	if err != nil {
		t.Fatal(err)
	}
	record.TimeUnixNano++
	next, err := normalizer.logOf(resource, "", nil, "", record)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != retry.ID || first.ID == next.ID {
		t.Fatalf("log IDs: first=%s retry=%s next nanosecond=%s", first.ID, retry.ID, next.ID)
	}
}

func TestLogIdentityKeepsAttributeOrigins(t *testing.T) {
	normalizer := New(normalizetest.Config())
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", "worker"), normalizetest.StringKeyValue("host.name", "host-1")}}
	record := &logspb.LogRecord{TimeUnixNano: uint64(time.Now().UnixNano())}
	record.Attributes = append(record.Attributes, normalizetest.StringKeyValue("host.name", "record-1"))
	first, err := normalizer.logOf(resource, "", nil, "", record)
	if err != nil {
		t.Fatal(err)
	}
	record.Attributes[0] = normalizetest.StringKeyValue("host.name", "record-2")
	second, err := normalizer.logOf(resource, "", nil, "", record)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Fatal("different record attributes collapsed behind a resource attribute")
	}
}

func TestLogRejectsOverflowingObservedTimestamp(t *testing.T) {
	normalizer := New(normalizetest.Config())
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", "worker")}}
	record := &logspb.LogRecord{TimeUnixNano: uint64(time.Now().UnixNano()), ObservedTimeUnixNano: maxSignedNanoseconds + 1}
	if _, err := normalizer.logOf(resource, "", nil, "", record); err == nil {
		t.Fatal("overflowing observed timestamp accepted")
	}
}

func TestLogRejectsInvalidSeverityNumber(t *testing.T) {
	normalizer := New(normalizetest.Config())
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", "worker")}}
	for _, number := range []logspb.SeverityNumber{-1, 25} {
		record := &logspb.LogRecord{TimeUnixNano: uint64(time.Now().UnixNano()), SeverityNumber: number}
		if _, err := normalizer.logOf(resource, "", nil, "", record); err == nil {
			t.Fatalf("invalid severity %d accepted", number)
		}
	}
}

func TestSensitiveAttributeKeys(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.RedactedKeys = []string{"internal.value"}
	normalizer := New(configuration)
	for _, key := range []string{"Authorization", "http.request.header.AUTHORIZATION", "Set-Cookie", "api/key", "credit.card", "user-password", "session_token", "internal.value"} {
		if !normalizer.redacts(key) {
			t.Fatalf("sensitive key %q was not redacted", key)
		}
	}
	for _, key := range []string{"service.name", "host.name", "http.response.status_code"} {
		if normalizer.redacts(key) {
			t.Fatalf("ordinary key %q was redacted", key)
		}
	}
}

func TestGenAIUsageCountersSurviveRedaction(t *testing.T) {
	integer := func(value int64) *commonpb.AnyValue {
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: value}}
	}
	keyValue := func(key string, value *commonpb.AnyValue) *commonpb.KeyValue {
		return &commonpb.KeyValue{Key: key, Value: value}
	}
	attributes := []*commonpb.KeyValue{
		keyValue("gen_ai.usage.input_tokens", integer(0)),
		keyValue("gen_ai.usage.output_tokens", integer(42)),
		keyValue("gen_ai.usage.input_tokens_secret", integer(7)),
		keyValue("GEN_AI.USAGE.OUTPUT_TOKENS", integer(7)),
		keyValue("gen_ai.request.token", integer(7)),
		keyValue("nested", &commonpb.AnyValue{Value: &commonpb.AnyValue_KvlistValue{KvlistValue: &commonpb.KeyValueList{
			Values: []*commonpb.KeyValue{keyValue("gen_ai.usage.input_tokens", integer(7))},
		}}}),
	}
	values, err := New(normalizetest.Config()).attributeValues(attributes)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"gen_ai.usage.input_tokens":        int64(0),
		"gen_ai.usage.output_tokens":       int64(42),
		"gen_ai.usage.input_tokens_secret": "[REDACTED]",
		"GEN_AI.USAGE.OUTPUT_TOKENS":       "[REDACTED]",
		"gen_ai.request.token":             "[REDACTED]",
		"nested":                           map[string]any{"gen_ai.usage.input_tokens": "[REDACTED]"},
	}
	if !reflect.DeepEqual(values, want) {
		t.Fatalf("attributes %#v, want %#v", values, want)
	}

	for name, value := range map[string]*commonpb.AnyValue{
		"string":   {Value: &commonpb.AnyValue_StringValue{StringValue: "12"}},
		"negative": integer(-1),
		"double":   {Value: &commonpb.AnyValue_DoubleValue{DoubleValue: 12}},
		"empty":    {},
	} {
		values, err := New(normalizetest.Config()).attributeValues([]*commonpb.KeyValue{keyValue("gen_ai.usage.input_tokens", value)})
		if err != nil {
			t.Fatal(err)
		}
		if values["gen_ai.usage.input_tokens"] != "[REDACTED]" {
			t.Fatalf("%s counter was kept: %#v", name, values)
		}
	}

	values, err = New(normalizetest.Config()).attributeValues([]*commonpb.KeyValue{keyValue("service.name", &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "api"}})})
	if err != nil {
		t.Fatal(err)
	}
	if _, found := values["gen_ai.usage.input_tokens"]; found {
		t.Fatalf("absent counter appeared: %#v", values)
	}

	configuration := normalizetest.Config()
	configuration.RedactedKeys = []string{"Gen_AI.Usage.Input_Tokens"}
	values, err = New(configuration).attributeValues([]*commonpb.KeyValue{keyValue("gen_ai.usage.input_tokens", integer(5))})
	if err != nil {
		t.Fatal(err)
	}
	if values["gen_ai.usage.input_tokens"] != "[REDACTED]" {
		t.Fatalf("configured redaction was bypassed: %#v", values)
	}
}

func BenchmarkSensitiveAttributeKey(b *testing.B) {
	normalizer := New(normalizetest.Config())
	for b.Loop() {
		if !normalizer.redacts("http.request.header.authorization") || normalizer.redacts("service.name") {
			b.Fatal("redaction mismatch")
		}
	}
}
