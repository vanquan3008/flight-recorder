package pipeline

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/observability/metrics"
)

func scrapeMetrics(t *testing.T, registry *metrics.Registry) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	registry.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return recorder.Body.String()
}

// An interrupted client receives no ACK, but events already admitted still commit. They are counted
// when they commit, and the client's resend relies on stable event IDs.
func TestInterruptedRequestStillCommitsAdmittedEventsAndCountsThem(t *testing.T) {
	registry := metrics.New("test", "test", "test")
	storeStarted, releaseStore := make(chan struct{}, 2), make(chan struct{})
	var stored []string
	pipe := New(Config{QueueSize: 4, QueueMaxBytes: 1 << 20, BatchSize: 4, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Second, FlushInterval: 10 * time.Millisecond},
		func(_ context.Context, events []telemetry.Event) error {
			storeStarted <- struct{}{}
			<-releaseStore
			for _, event := range events {
				stored = append(stored, event.ID)
			}
			return nil
		}, registry)
	pipe.Start()

	request, cancelRequest := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() {
		persisted, _, err := pipe.Submit(request, []telemetry.Event{{ID: "log", Signal: telemetry.SignalLog}, {ID: "span", Signal: telemetry.SignalTrace}})
		if persisted != 0 {
			err = errors.Join(err, errors.New("interrupted request reported committed events"))
		}
		result <- err
	}()
	<-storeStarted
	cancelRequest()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted request = %v, want context.Canceled", err)
	}
	if body := scrapeMetrics(t, registry); strings.Contains(body, "tracepilot_ingested_records_total{") {
		t.Fatalf("records counted before they committed:\n%s", body)
	}

	close(releaseStore)
	shutdown, cancelShutdown := context.WithTimeout(context.Background(), time.Second)
	defer cancelShutdown()
	if err := pipe.Shutdown(shutdown); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 || pipe.inflightEvents.Load() != 0 || pipe.inflightBytes.Load() != 0 {
		t.Fatalf("stored=%v inflight=%d bytes=%d; admitted events must commit and release their budget", stored, pipe.inflightEvents.Load(), pipe.inflightBytes.Load())
	}
	body := scrapeMetrics(t, registry)
	for _, want := range []string{`tracepilot_ingested_records_total{signal="logs"} 1`, `tracepilot_ingested_records_total{signal="traces"} 1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("scrape is missing %q:\n%s", want, body)
		}
	}
}

// Metrics backpressure is retryable: the points are not counted as permanently rejected.
func TestMetricsBackpressureIsRetryableOverloadNotARejection(t *testing.T) {
	registry := metrics.New("test", "test", "test")
	storeStarted, releaseStore := make(chan struct{}, 1), make(chan struct{})
	pipe := NewMetricsPipeline(MetricsPipelineConfig{QueueSize: 1, BatchSize: 1, Workers: 1, Metrics: registry}, func(context.Context, []telemetry.MetricDataPoint) error {
		storeStarted <- struct{}{}
		<-releaseStore
		return nil
	})
	pipe.Start()
	held := make(chan error, 1)
	go func() {
		_, _, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{{MetricName: "held"}})
		held <- err
	}()
	<-storeStarted
	if persisted, rejected, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{{MetricName: "over"}}); persisted != 0 || rejected != 0 || !errors.Is(err, ErrUnavailable) || !errors.Is(err, ErrOverloaded) {
		t.Fatalf("overloaded metrics request = (%d, %d, %v), want a retryable overload", persisted, rejected, err)
	}
	close(releaseStore)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	shutdown, cancelShutdown := context.WithTimeout(context.Background(), time.Second)
	defer cancelShutdown()
	if err := pipe.Shutdown(shutdown); err != nil {
		t.Fatal(err)
	}
	body := scrapeMetrics(t, registry)
	if strings.Contains(body, "tracepilot_rejected_records_total{") {
		t.Fatalf("retryable backpressure was counted as a permanent rejection:\n%s", body)
	}
	if want := `tracepilot_ingested_records_total{signal="metrics"} 1`; !strings.Contains(body, want) {
		t.Fatalf("scrape is missing %q:\n%s", want, body)
	}
}
