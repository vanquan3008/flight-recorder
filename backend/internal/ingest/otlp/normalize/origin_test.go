package normalize

import (
	"reflect"
	"strings"
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize/normalizetest"
)

// logOf normalizes one record as the only one of its group.
func (normalizer *Normalizer) logOf(resource *resourcepb.Resource, resourceSchemaURL string, scope *commonpb.InstrumentationScope, scopeSchemaURL string, record *logspb.LogRecord) (telemetry.Event, error) {
	origin, err := normalizer.logSource(resource, resourceSchemaURL, scope, scopeSchemaURL)
	if err != nil {
		return telemetry.Event{}, err
	}
	return normalizer.logRecord(origin, record)
}

// spanOf normalizes one span as the only one of its group.
func (normalizer *Normalizer) spanOf(resource *resourcepb.Resource, resourceSchemaURL string, scope *commonpb.InstrumentationScope, scopeSchemaURL string, span *tracepb.Span) (telemetry.Event, error) {
	origin, err := normalizer.source(resource, resourceSchemaURL, scope, scopeSchemaURL)
	if err != nil {
		return telemetry.Event{}, err
	}
	return normalizer.span(origin, span)
}

func logGroup(resource *resourcepb.Resource, records ...*logspb.LogRecord) *logspb.ResourceLogs {
	return &logspb.ResourceLogs{Resource: resource, ScopeLogs: []*logspb.ScopeLogs{{
		Scope:      &commonpb.InstrumentationScope{Name: "lib", Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("shared", "scope"), normalizetest.StringKeyValue("both", "scope")}},
		LogRecords: records,
	}}}
}

func TestRecordsOfOneGroupInheritItsAttributesWithoutMixingTheirOwn(t *testing.T) {
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("service.name", "api"), normalizetest.StringKeyValue("shared", "resource")}}
	record := func(value string) *logspb.LogRecord {
		return &logspb.LogRecord{TimeUnixNano: repairAt, Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("shared", value), normalizetest.StringKeyValue("both", value), normalizetest.StringKeyValue("own", value)}}
	}
	events, rejected := New(normalizetest.Config()).Logs([]*logspb.ResourceLogs{logGroup(resource, record("a"), record("b"))}, nil)
	if rejected != 0 || len(events) != 2 || events[0].ID == events[1].ID {
		t.Fatalf("events = %+v, rejected %d", events, rejected)
	}
	for index, value := range []string{"a", "b"} {
		if want := map[string]any{"service.name": "api", "shared": "resource", "both": "scope", "own": value}; !reflect.DeepEqual(events[index].Attributes, want) {
			t.Errorf("merged = %v, want %v", events[index].Attributes, want)
		}
		if want := map[string]any{"shared": value, "both": value, "own": value}; !reflect.DeepEqual(events[index].RecordAttributes, want) {
			t.Errorf("own = %v, want %v", events[index].RecordAttributes, want)
		}
	}
}

func TestResourcesCutToTheSameTextKeepTheirOwnLogIDs(t *testing.T) {
	log := func(ending string) telemetry.Event {
		resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{normalizetest.StringKeyValue("process.command_line", strings.Repeat("x", 4096)+ending)}}
		event, err := New(normalizetest.Config()).logOf(resource, "", nil, "", &logspb.LogRecord{TimeUnixNano: repairAt})
		if err != nil {
			t.Fatal(err)
		}
		return event
	}
	if first, other := log("a"), log("b"); first.ID == other.ID || !reflect.DeepEqual(first.ResourceAttributes, other.ResourceAttributes) {
		t.Fatalf("IDs %s and %s for %v", first.ID, other.ID, first.ResourceAttributes)
	}
}
