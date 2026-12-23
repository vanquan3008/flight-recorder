package normalize

import (
	"bytes"
	"testing"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize/normalizetest"
)

func TestNormalizeSpanClassifiesOnlyItsOwnProtocolAttributes(t *testing.T) {
	at := uint64(time.Now().UnixNano())
	resource := &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
		normalizetest.StringKeyValue("service.name", "api"),
		normalizetest.StringKeyValue("db.system", "resource-must-not-classify-spans"),
	}}
	for _, test := range []struct {
		name       string
		attributes []*commonpb.KeyValue
		want       telemetry.EventType
	}{
		{"non-HTTP server", nil, telemetry.EventCustom},
		{"HTTP server", []*commonpb.KeyValue{normalizetest.StringKeyValue("http.request.method", "GET")}, telemetry.EventHTTPServer},
		{"stable database", []*commonpb.KeyValue{normalizetest.StringKeyValue("db.system.name", "redis")}, telemetry.EventDatabase},
		{"RPC server", []*commonpb.KeyValue{normalizetest.StringKeyValue("rpc.system", "grpc")}, telemetry.EventRPC},
	} {
		t.Run(test.name, func(t *testing.T) {
			span := &tracepb.Span{TraceId: bytes.Repeat([]byte{1}, 16), SpanId: bytes.Repeat([]byte{2}, 8),
				Kind: tracepb.Span_SPAN_KIND_SERVER, StartTimeUnixNano: at, EndTimeUnixNano: at + 1,
				Attributes: test.attributes,
				Events: []*tracepb.Span_Event{{TimeUnixNano: at, Name: "query", Attributes: []*commonpb.KeyValue{
					normalizetest.StringKeyValue("db.system", "event-must-not-classify-parent"),
				}}},
			}
			event, err := New(normalizetest.Config()).spanOf(resource, "", nil, "", span)
			if err != nil || event.Type != test.want {
				t.Fatalf("normalized type = %q, %v; want %q", event.Type, err, test.want)
			}
		})
	}
}
