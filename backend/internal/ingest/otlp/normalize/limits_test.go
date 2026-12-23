package normalize

import (
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize/normalizetest"
)

func numbered(prefix string, count int) []*commonpb.KeyValue {
	attributes := make([]*commonpb.KeyValue, count)
	for index := range attributes {
		attributes[index] = normalizetest.StringKeyValue(fmt.Sprintf("%s.%02d", prefix, index), "value")
	}
	return attributes
}

// Test limits: 16 attributes, 1,024 bytes a value, 4 levels.
func TestExtraLogAttributesAreDroppedAndCounted(t *testing.T) {
	own := append(numbered("own", 20), normalizetest.StringKeyValue("request.id", "req-1"), normalizetest.StringKeyValue("", "no key"), normalizetest.StringKeyValue("own.00", "repeated"))
	resource := &resourcepb.Resource{Attributes: append(numbered("resource", 17), normalizetest.StringKeyValue("service.name", "api"))}
	log := func(attributes []*commonpb.KeyValue) *logspb.LogRecord {
		return &logspb.LogRecord{TimeUnixNano: repairAt, Attributes: attributes, DroppedAttributesCount: 3}
	}
	event, err := New(normalizetest.Config()).logOf(resource, "", nil, "", log(own))
	if err != nil {
		t.Fatal(err)
	}
	if len(event.RecordAttributes) != 17 || event.RecordAttributes["own.15"] == nil || event.RecordAttributes["own.16"] != nil || event.RecordAttributes["own.00"] != "value" {
		t.Errorf("own attributes = %v, want the first 16 and the request ID", event.RecordAttributes)
	}
	if event.ServiceName != "api" || event.RequestID != "req-1" || len(event.ResourceAttributes) != 17 {
		t.Errorf("service %q, request %q, %d resource attributes", event.ServiceName, event.RequestID, len(event.ResourceAttributes))
	}
	// Three by the SDK, four and one without a key from the log, one from the resource.
	if event.DroppedAttributes != 9 {
		t.Errorf("dropped = %d, want 9", event.DroppedAttributes)
	}
	own[19] = normalizetest.StringKeyValue("own.19", "another value")
	if other, err := New(normalizetest.Config()).logOf(resource, "", nil, "", log(own)); err != nil || other.ID == event.ID {
		t.Errorf("logs that differ only in a dropped attribute share ID %s, %v", other.ID, err)
	}
}

func nest(levels int, leaf *commonpb.KeyValue) *commonpb.AnyValue {
	value := mapValue(leaf)
	for range levels - 1 {
		value = mapValue(&commonpb.KeyValue{Key: "n", Value: value})
	}
	return value
}

func TestDeepLogValuesBecomeTextAtTheLastLevel(t *testing.T) {
	event := repairedLog(t, New(normalizetest.Config()), &logspb.LogRecord{
		Body:       nest(6, normalizetest.StringKeyValue("password", "hunter2")),
		Attributes: []*commonpb.KeyValue{{Key: "deep", Value: nest(6, normalizetest.StringKeyValue("leaf", "x"))}, {Key: "allowed", Value: nest(4, normalizetest.StringKeyValue("leaf", "x"))}},
	})
	inside := func(value any) any {
		return map[string]any{"n": map[string]any{"n": map[string]any{"n": map[string]any{"n": value}}}}
	}
	if want := inside(`{"n":{"password":"[REDACTED]"}}`); !reflect.DeepEqual(event.LogBody, want) {
		t.Errorf("body = %#v, want %#v", event.LogBody, want)
	}
	if want := inside(`{"n":{"leaf":"x"}}`); !reflect.DeepEqual(event.RecordAttributes["deep"], want) {
		t.Errorf("attribute = %#v, want %#v", event.RecordAttributes["deep"], want)
	}
	if want := map[string]any{"n": map[string]any{"n": map[string]any{"n": map[string]any{"leaf": "x"}}}}; !reflect.DeepEqual(event.RecordAttributes["allowed"], want) {
		t.Errorf("a value within the limit changed: %#v", event.RecordAttributes["allowed"])
	}
	// A value that could overflow a recursive reader is stored as shallow as any other.
	repairedLog(t, New(normalizetest.Config()), &logspb.LogRecord{Body: nest(3000, normalizetest.StringKeyValue("leaf", "x"))})
}

func TestWideLogBodiesAndOddNumbersAreKept(t *testing.T) {
	configuration := normalizetest.Config()
	configuration.MaxLogBodyBytes = 64 << 10
	list := &commonpb.ArrayValue{}
	for index := range 40 {
		list.Values = append(list.Values, &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: int64(index)}})
	}
	number := func(value float64) *commonpb.AnyValue {
		return &commonpb.AnyValue{Value: &commonpb.AnyValue_DoubleValue{DoubleValue: value}}
	}
	body := append(numbered("field", 40), &commonpb.KeyValue{Key: "list", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_ArrayValue{ArrayValue: list}}}, normalizetest.StringKeyValue("", "empty key"))
	event := repairedLog(t, New(configuration), &logspb.LogRecord{Body: mapValue(body...), Attributes: []*commonpb.KeyValue{
		{Key: "nan", Value: number(math.NaN())}, {Key: "up", Value: number(math.Inf(1))}, {Key: "down", Value: number(math.Inf(-1))},
	}})
	stored, _ := event.LogBody.(map[string]any)
	if values, _ := stored["list"].([]any); len(stored) != 42 || len(values) != 40 || stored[""] != "empty key" || event.DroppedAttributes != 0 {
		t.Errorf("body kept %d fields and %d list values, dropped %d", len(stored), len(values), event.DroppedAttributes)
	}
	if want := map[string]any{"nan": "NaN", "up": "Infinity", "down": "-Infinity"}; !reflect.DeepEqual(event.RecordAttributes, want) {
		t.Errorf("numbers = %v, want %v", event.RecordAttributes, want)
	}
}

func TestSpansOverTheLimitsAreShortenedNotLost(t *testing.T) {
	long := strings.Repeat("x", 2000)
	good := &tracepb.Span_Link{TraceId: []byte("0123456789abcdef"), SpanId: []byte("12345678"), TraceState: "a\x00=b", Attributes: numbered("link", 18)}
	span := exceptionSpan(
		&tracepb.Span_Event{TimeUnixNano: repairAt, Name: long, Attributes: append(numbered("event", 18), normalizetest.StringKeyValue("sql", long))},
		&tracepb.Span_Event{Name: "no time"}, &tracepb.Span_Event{TimeUnixNano: maxSignedNanoseconds + 1},
	)
	span.Name, span.Status.Message, span.TraceState = "GET \x00/x", "token=abc "+long, long
	span.Links = []*tracepb.Span_Link{good, {TraceId: []byte("short")}}
	span.Attributes = append([]*commonpb.KeyValue{normalizetest.StringKeyValue("db.query.text", long)}, numbered("own", 18)...)
	span.DroppedAttributesCount, span.DroppedEventsCount, span.DroppedLinksCount = 1, 1, 1
	configuration := normalizetest.Config()
	configuration.ScrubFreeText = true
	event, err := New(configuration).spanOf(serviceResource(), "", nil, "", span)
	if err != nil {
		t.Fatalf("span was rejected: %v", err)
	}
	if event.DroppedAttributes != 4 || event.DroppedEvents != 3 || event.DroppedLinks != 2 {
		t.Errorf("dropped %d attributes, %d events, %d links", event.DroppedAttributes, event.DroppedEvents, event.DroppedLinks)
	}
	if len(event.SpanEvents) != 1 || event.SpanEvents[0].DroppedAttributes != 3 || len(event.SpanLinks) != 1 || event.SpanLinks[0].DroppedAttributes != 2 || event.SpanLinks[0].TraceState != "a=b" {
		t.Errorf("events %+v, links %+v", event.SpanEvents, event.SpanLinks)
	}
	if event.Operation != "GET /x" || !strings.HasPrefix(event.StatusMessage, "token="+redacted) {
		t.Errorf("name %q, status %q", event.Operation, event.StatusMessage)
	}
	for name, text := range map[string]any{"attribute": event.RecordAttributes["db.query.text"], "status": event.StatusMessage, "state": event.TraceState, "event name": event.SpanEvents[0].Name} {
		if text, _ := text.(string); encodedLength(text) > 1024 || !strings.HasSuffix(text, truncationMarker) {
			t.Errorf("%s was not cut: %d bytes", name, len(text))
		}
	}
	for name, change := range map[string]func(*tracepb.Span){
		"no trace ID": func(span *tracepb.Span) { span.TraceId = nil }, "no start": func(span *tracepb.Span) { span.StartTimeUnixNano = 0 },
	} {
		broken := exceptionSpan()
		change(broken)
		if _, err := New(configuration).spanOf(serviceResource(), "", nil, "", broken); err == nil {
			t.Errorf("%s: span accepted", name)
		}
	}
}

// Attributes identify a metric series, so shortening them would merge different series.
func TestMetricAttributesStayStrict(t *testing.T) {
	for name, attributes := range map[string][]*commonpb.KeyValue{
		"long": {normalizetest.StringKeyValue("sql", strings.Repeat("x", 2000))}, "NUL": {normalizetest.StringKeyValue("note", "a\x00b")},
		"many": numbered("many", 17), "deep": {{Key: "deep", Value: nest(6, normalizetest.StringKeyValue("leaf", "x"))}}, "no key": {normalizetest.StringKeyValue("", "x")},
	} {
		if _, err := New(normalizetest.Config()).attributeValues(attributes); err == nil {
			t.Errorf("%s: attributes accepted", name)
		}
	}
}
