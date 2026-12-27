package normalize

import (
	"bytes"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize/normalizetest"
)

func javaStack(frames int) string {
	var builder strings.Builder
	builder.WriteString("java.lang.IllegalStateException: payment declined\n")
	for index := range frames {
		builder.WriteString("\tat com.example.checkout.PaymentService.charge(PaymentService.java:")
		builder.WriteString(strings.Repeat("1", 1+index%3))
		builder.WriteString(")\n")
	}
	return builder.String()
}

func exceptionSpan(events ...*tracepb.Span_Event) *tracepb.Span {
	startedAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	return &tracepb.Span{
		TraceId:           bytes.Repeat([]byte{3}, 16),
		SpanId:            bytes.Repeat([]byte{4}, 8),
		Name:              "POST /pay",
		Kind:              tracepb.Span_SPAN_KIND_SERVER,
		StartTimeUnixNano: uint64(startedAt.UnixNano()),
		EndTimeUnixNano:   uint64(startedAt.Add(5 * time.Millisecond).UnixNano()),
		Status:            &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR, Message: "payment declined"},
		Events:            events,
	}
}

func exceptionEvent(errorType, message, stack string, escaped bool) *tracepb.Span_Event {
	attributes := []*commonpb.KeyValue{
		normalizetest.StringKeyValue("exception.type", errorType),
		normalizetest.StringKeyValue("exception.message", message),
	}
	if stack != "" {
		attributes = append(attributes, normalizetest.StringKeyValue("exception.stacktrace", stack))
	}
	if escaped {
		attributes = append(attributes, &commonpb.KeyValue{Key: "exception.escaped", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_BoolValue{BoolValue: true}}})
	}
	return &tracepb.Span_Event{TimeUnixNano: uint64(time.Date(2026, 12, 1, 9, 0, 0, 1000, time.UTC).UnixNano()), Name: "exception", Attributes: attributes}
}

var checkoutResource = &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", "checkout")}}

func TestLongStacktraceDoesNotRejectTheFailingSpan(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.MaxLogBodyBytes = 64 << 10
	stack := javaStack(200)
	if len(stack) <= configuration.MaxAttributeValueBytes || len(stack) > configuration.MaxLogBodyBytes {
		t.Fatalf("fixture stack is %d bytes; it must exceed the attribute limit and fit the body limit", len(stack))
	}
	event, err := New(configuration).spanOf(checkoutResource, "", nil, "", exceptionSpan(exceptionEvent("java.lang.IllegalStateException", "payment declined", stack, true)))
	if err != nil {
		t.Fatalf("a long stack trace rejected the span: %v", err)
	}
	if event.Stacktrace != stack {
		t.Fatalf("stack trace kept %d of %d bytes", len(event.Stacktrace), len(stack))
	}
	if event.ErrorType != "java.lang.IllegalStateException" || event.ErrorMessage != "payment declined" {
		t.Fatalf("error = %q %q", event.ErrorType, event.ErrorMessage)
	}
	stored, _ := event.SpanEvents[0].Attributes["exception.stacktrace"].(string)
	if stored == "" || len(stored) > normalizetest.Config().MaxAttributeValueBytes || !strings.HasPrefix(stack, strings.TrimSuffix(stored, truncationMarker)) {
		t.Fatalf("span event keeps %d bytes, want a truncated prefix within the attribute limit", len(stored))
	}
}

func TestStacktraceAboveItsOwnLimitIsTruncated(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.MaxLogBodyBytes = 8 << 10
	stack := javaStack(4000)
	if len(stack) <= configuration.MaxLogBodyBytes {
		t.Fatalf("fixture stack is %d bytes; it must exceed %d", len(stack), configuration.MaxLogBodyBytes)
	}
	event, err := New(configuration).spanOf(checkoutResource, "", nil, "", exceptionSpan(exceptionEvent("E", "m", stack, false)))
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(event.Stacktrace) > configuration.MaxLogBodyBytes || !strings.HasSuffix(event.Stacktrace, truncationMarker) {
		t.Fatalf("stack trace is %d bytes, want at most %d ending in the marker", len(event.Stacktrace), configuration.MaxLogBodyBytes)
	}
}

func TestEscapedExceptionDescribesTheSpan(t *testing.T) {
	span := exceptionSpan(
		exceptionEvent("RetryableError", "attempt 1 failed", "", false),
		exceptionEvent("FatalError", "gave up", "", true),
		exceptionEvent("CleanupError", "close failed", "", false),
	)
	event, err := New(normalizetest.Config()).spanOf(checkoutResource, "", nil, "", span)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if event.ErrorType != "FatalError" || event.ErrorMessage != "gave up" {
		t.Fatalf("error = %q %q, want the escaped exception", event.ErrorType, event.ErrorMessage)
	}
}

func TestLastExceptionDescribesTheSpanWithoutAnEscapedOne(t *testing.T) {
	span := exceptionSpan(exceptionEvent("FirstError", "first", "", false), exceptionEvent("LastError", "last", "", false))
	event, err := New(normalizetest.Config()).spanOf(checkoutResource, "", nil, "", span)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if event.ErrorType != "LastError" || event.ErrorMessage != "last" {
		t.Fatalf("error = %q %q, want the last exception", event.ErrorType, event.ErrorMessage)
	}
}

func TestExceptionKeysOnTheSpanDescribeItWithoutAnEvent(t *testing.T) {
	span := exceptionSpan()
	span.Attributes = exceptionEvent("SpanError", "failed", javaStack(3), false).GetAttributes()
	event, err := New(normalizetest.Config()).spanOf(checkoutResource, "", nil, "", span)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if event.Type != telemetry.EventException || event.ErrorType != "SpanError" || event.Stacktrace != javaStack(3) {
		t.Fatalf("type=%q error=%q stack=%q", event.Type, event.ErrorType, event.Stacktrace)
	}
}

func TestLinkedSpanDoesNotDescribeTheSpan(t *testing.T) {
	span := exceptionSpan()
	span.Status = nil
	span.Links = []*tracepb.Span_Link{{
		TraceId: bytes.Repeat([]byte{5}, 16), SpanId: bytes.Repeat([]byte{6}, 8),
		Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("exception.type", "Elsewhere"), normalizetest.IntKeyValue("http.response.status_code", 503)},
	}}
	event, err := New(normalizetest.Config()).spanOf(checkoutResource, "", nil, "", span)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if event.Type == telemetry.EventException || event.ErrorType != "" || event.HTTPStatus != 0 {
		t.Fatalf("type=%q error=%q http=%d, want nothing from the link", event.Type, event.ErrorType, event.HTTPStatus)
	}
}

func TestRedactedStacktraceIsNotKept(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.RedactedKeys = append(configuration.RedactedKeys, "exception.stacktrace")
	event, err := New(configuration).spanOf(checkoutResource, "", nil, "", exceptionSpan(exceptionEvent("E", "m", javaStack(3), false)))
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if event.Stacktrace != "" || event.SpanEvents[0].Attributes["exception.stacktrace"] != "[REDACTED]" {
		t.Fatalf("redacted stack trace kept: %q / %v", event.Stacktrace, event.SpanEvents[0].Attributes["exception.stacktrace"])
	}
}

func TestLogRecordKeepsItsStacktrace(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.MaxLogBodyBytes = 64 << 10
	stack := javaStack(200)
	record := &logspb.LogRecord{
		TimeUnixNano:   uint64(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC).UnixNano()),
		SeverityNumber: logspb.SeverityNumber_SEVERITY_NUMBER_ERROR,
		Body:           &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "charge failed"}},
		Attributes: []*commonpb.KeyValue{
			normalizetest.StringKeyValue("exception.type", "java.lang.IllegalStateException"),
			normalizetest.StringKeyValue("exception.stacktrace", stack),
		},
	}
	event, err := New(configuration).logOf(checkoutResource, "", nil, "", record)
	if err != nil {
		t.Fatalf("a long stack trace rejected the log record: %v", err)
	}
	if event.Stacktrace != stack || event.ErrorType != "java.lang.IllegalStateException" {
		t.Fatalf("stack trace kept %d of %d bytes, type %q", len(event.Stacktrace), len(stack), event.ErrorType)
	}
}

func TestTruncateEncodedFitsTheEncodedLimit(t *testing.T) {
	value := strings.Repeat("\tat <ẞ> \"x\"\n", 400)
	for _, limit := range []int{16, 17, 100, 1024} {
		cut := truncateEncoded(value, limit)
		if encodedLength(cut) > limit || !utf8.ValidString(cut) || !strings.HasSuffix(cut, truncationMarker) {
			t.Fatalf("limit %d: %d encoded bytes, valid=%t, %q", limit, encodedLength(cut), utf8.ValidString(cut), cut)
		}
		if !strings.HasPrefix(value, strings.TrimSuffix(cut, truncationMarker)) {
			t.Fatalf("limit %d: %q is not a prefix", limit, cut)
		}
	}
	if cut := truncateEncoded(value, 4); cut != "" {
		t.Fatalf("a limit below the marker kept %q", cut)
	}
	if short := "fits"; truncateEncoded(short, 100) != short {
		t.Fatal("a short value was changed")
	}
}
