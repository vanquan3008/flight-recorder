package otlp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectormetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize/normalizetest"
	"github.com/vanquan3008/tracepilot/internal/ingest/pipeline"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
)

const oneMetricPoint = `{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeMetrics":[{"metrics":[{"name":"requests","gauge":{"dataPoints":[{"timeUnixNano":"1791507600123456789","asDouble":1}]}}]}]}]}`

func scrapeRegistry(t *testing.T, registry *metrics.Registry) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	registry.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return recorder.Body.String()
}

type failingSubmitter struct{ err error }

func (submitter failingSubmitter) Submit(context.Context, []telemetry.Event) (int, int, error) {
	return 0, 0, submitter.err
}

// A retryable failure is counted once per submitted record with a fixed reason, and never as a
// permanent rejection.
func TestRetryableFailuresAreCountedByReasonNotAsRejections(t *testing.T) {
	overload := errors.Join(pipeline.ErrUnavailable, pipeline.ErrOverloaded, context.DeadlineExceeded)
	for _, test := range []struct {
		name, reason string
		err          error
		cancelled    bool
	}{
		{"overload", "overload", overload, false},
		{"shutdown", "unavailable", pipeline.ErrUnavailable, false},
		{"storage", "storage", errors.New("clickhouse unavailable"), false},
		{"interrupted client", "cancelled", context.Canceled, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			registry := metrics.New("test", "test", "test")
			receiver := NewReceiver(normalizetest.Config(), failingSubmitter{err: test.err}, metricsStub{err: test.err}, registry, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if test.cancelled {
				cancel()
			}
			var metricsRequest collectormetricspb.ExportMetricsServiceRequest
			if err := protojson.Unmarshal([]byte(oneMetricPoint), &metricsRequest); err != nil {
				t.Fatal(err)
			}
			if _, err := receiver.exportMetrics(ctx, &metricsRequest); err == nil {
				t.Fatal("a retryable metrics failure was acknowledged")
			}
			var logsRequest collectorlogspb.ExportLogsServiceRequest
			if err := protojson.Unmarshal([]byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeLogs":[{"logRecords":[{"timeUnixNano":"1791507600123456789","body":{"stringValue":"a"}},{"timeUnixNano":"1791507600123456790","body":{"stringValue":"b"}}]}]}]}`), &logsRequest); err != nil {
				t.Fatal(err)
			}
			if _, err := receiver.exportLogs(ctx, &logsRequest); err == nil {
				t.Fatal("a retryable logs failure was acknowledged")
			}
			body := scrapeRegistry(t, registry)
			for _, want := range []string{
				`tracepilot_retryable_records_total{reason="` + test.reason + `",signal="metrics"} 1`,
				`tracepilot_retryable_records_total{reason="` + test.reason + `",signal="logs"} 2`,
			} {
				if !strings.Contains(body, want) {
					t.Fatalf("scrape is missing %q:\n%s", want, body)
				}
			}
			for _, unwanted := range []string{"tracepilot_rejected_records_total{", "tracepilot_ingested_records_total{"} {
				if strings.Contains(body, unwanted) {
					t.Fatalf("retryable failure reported %s:\n%s", unwanted, body)
				}
			}
		})
	}
}

// Without a metrics pipeline nothing is stored, so the points must not be acknowledged as stored.
func TestMetricsWithoutAPipelineAreRejectedNotAcknowledged(t *testing.T) {
	registry := metrics.New("test", "test", "test")
	receiver := NewReceiver(normalizetest.Config(), &eventCollector{}, nil, registry, nil)
	var request collectormetricspb.ExportMetricsServiceRequest
	if err := protojson.Unmarshal([]byte(oneMetricPoint), &request); err != nil {
		t.Fatal(err)
	}
	response, err := receiver.exportMetrics(context.Background(), &request)
	if err != nil || response.GetPartialSuccess().GetRejectedDataPoints() != 1 {
		t.Fatalf("response = %+v, error = %v; want the point rejected without a retry", response, err)
	}
	if want := `tracepilot_rejected_records_total{reason="unconfigured",signal="metrics"} 1`; !strings.Contains(scrapeRegistry(t, registry), want) {
		t.Fatalf("scrape is missing %q", want)
	}
}
