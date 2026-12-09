package otlp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectormetricspb "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize/normalizetest"
	"github.com/vanquan3008/tracepilot/internal/ingest/pipeline"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
)

const (
	oneMetricPoint = `{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeMetrics":[{"metrics":[{"name":"requests","gauge":{"dataPoints":[{"timeUnixNano":"1791507600123456789","asDouble":1}]}}]}]}]}`
	twoLogRecords  = `{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeLogs":[{"logRecords":[{"timeUnixNano":"1791507600123456789","body":{"stringValue":"a"}},{"timeUnixNano":"1791507600123456790","body":{"stringValue":"b"}}]}]}]}`
)

// failingSubmitter fails every request after finding some of its events invalid.
type failingSubmitter struct {
	invalid int
	err     error
}

func (submitter failingSubmitter) Submit(context.Context, []telemetry.Event) (int, int, error) {
	return 0, submitter.invalid, submitter.err
}

func decodeJSON[Message proto.Message](t *testing.T, body string, message Message) Message {
	t.Helper()
	if err := protojson.Unmarshal([]byte(body), message); err != nil {
		t.Fatal(err)
	}
	return message
}

func scrape(t *testing.T, registry *metrics.Registry) string {
	t.Helper()
	response := httptest.NewRecorder()
	registry.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return response.Body.String()
}

func TestRetryableFailuresAreCountedByReasonNotAsRejections(t *testing.T) {
	for _, test := range []struct {
		reason    string
		err       error
		cancelled bool
	}{
		{reason: "overload", err: errors.Join(pipeline.ErrUnavailable, pipeline.ErrOverloaded, context.DeadlineExceeded)},
		{reason: "unavailable", err: pipeline.ErrUnavailable},
		{reason: "storage", err: errors.New("clickhouse unavailable")},
		{reason: "storage", err: context.DeadlineExceeded},
		{reason: "cancelled", err: context.Canceled, cancelled: true},
	} {
		t.Run(fmt.Sprintf("%s from %v", test.reason, test.err), func(t *testing.T) {
			registry := metrics.New("test", "test", "test")
			receiver := NewReceiver(normalizetest.Config(), failingSubmitter{invalid: 1, err: test.err}, metricsStub{rejected: 1, err: test.err}, registry, nil)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if test.cancelled {
				cancel()
			}
			if _, err := receiver.exportLogs(ctx, decodeJSON(t, twoLogRecords, &collectorlogspb.ExportLogsServiceRequest{})); err == nil {
				t.Fatal("failed logs were acknowledged")
			}
			if _, err := receiver.exportMetrics(ctx, decodeJSON(t, oneMetricPoint, &collectormetricspb.ExportMetricsServiceRequest{})); err == nil {
				t.Fatal("failed metrics were acknowledged")
			}

			body := scrape(t, registry)
			for _, want := range []string{
				fmt.Sprintf(`tracepilot_retryable_records_total{reason=%q,signal="logs"} 2`, test.reason),
				fmt.Sprintf(`tracepilot_retryable_records_total{reason=%q,signal="metrics"} 1`, test.reason),
			} {
				if !strings.Contains(body, want) {
					t.Errorf("missing %q:\n%s", want, body)
				}
			}
			if strings.Contains(body, "tracepilot_rejected_records_total{") {
				t.Errorf("records to resend were counted as rejected:\n%s", body)
			}
		})
	}
}

func TestMetricsWithoutAPipelineAreRejectedNotAcknowledged(t *testing.T) {
	registry := metrics.New("test", "test", "test")
	receiver := NewReceiver(normalizetest.Config(), &eventCollector{}, nil, registry, nil)
	response, err := receiver.exportMetrics(context.Background(), decodeJSON(t, oneMetricPoint, &collectormetricspb.ExportMetricsServiceRequest{}))
	if err != nil || response.GetPartialSuccess().GetRejectedDataPoints() != 1 {
		t.Fatalf("response = %v, %v; want the point rejected without a retry", response, err)
	}
	if want := `tracepilot_rejected_records_total{reason="unconfigured",signal="metrics"} 1`; !strings.Contains(scrape(t, registry), want) {
		t.Fatalf("missing %q", want)
	}
	response, err = receiver.exportMetrics(context.Background(), &collectormetricspb.ExportMetricsServiceRequest{})
	if err != nil || response.GetPartialSuccess() != nil {
		t.Fatalf("empty request = %v, %v; want plain success", response, err)
	}
}
