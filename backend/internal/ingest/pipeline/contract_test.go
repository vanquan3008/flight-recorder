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

func scrape(t *testing.T, registry *metrics.Registry) string {
	t.Helper()
	response := httptest.NewRecorder()
	registry.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return response.Body.String()
}

func TestInterruptedRequestStillCommitsAdmittedEventsAndCountsThem(t *testing.T) {
	registry := metrics.New("test", "test", "test")
	storeStarted, releaseStore := make(chan struct{}, 2), make(chan struct{})
	var stored []string
	pipe := New(Config{QueueSize: 4, QueueMaxBytes: 1 << 20, BatchSize: 2, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Minute, FlushInterval: time.Minute},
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
	interrupted := make(chan error, 1)
	go func() {
		_, _, err := pipe.Submit(request, []telemetry.Event{{ID: "log", Signal: telemetry.SignalLog}, {ID: "span", Signal: telemetry.SignalTrace}})
		interrupted <- err
	}()
	<-storeStarted
	cancelRequest()
	if err := <-interrupted; !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted request = %v, want context.Canceled", err)
	}
	if body := scrape(t, registry); strings.Contains(body, "tracepilot_ingested_records_total{") {
		t.Fatalf("events were counted before they committed:\n%s", body)
	}

	close(releaseStore)
	if err := pipe.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(stored) != 2 || pipe.inflightEvents.Load() != 0 {
		t.Fatalf("stored %v with %d events still reserved", stored, pipe.inflightEvents.Load())
	}
	if !pipe.byteBudget.TryAcquire(1 << 20) {
		t.Fatal("byte budget still reserved after shutdown")
	}
	pipe.byteBudget.Release(1 << 20)
	body := scrape(t, registry)
	for _, want := range []string{`tracepilot_ingested_records_total{signal="logs"} 1`, `tracepilot_ingested_records_total{signal="traces"} 1`} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q:\n%s", want, body)
		}
	}
}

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
	persisted, rejected, err := pipe.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{{MetricName: "over"}})
	if persisted != 0 || rejected != 0 || !errors.Is(err, ErrOverloaded) {
		t.Fatalf("overloaded request = (%d, %d, %v), want (0, 0, ErrOverloaded)", persisted, rejected, err)
	}
	close(releaseStore)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	if err := pipe.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	body := scrape(t, registry)
	if strings.Contains(body, "tracepilot_rejected_records_total{") {
		t.Fatalf("backpressure was counted as a permanent rejection:\n%s", body)
	}
	if want := `tracepilot_ingested_records_total{signal="metrics"} 1`; !strings.Contains(body, want) {
		t.Fatalf("missing %q:\n%s", want, body)
	}
}

func TestMetricsStorageFailureIsNeitherRejectedNorIngested(t *testing.T) {
	registry := metrics.New("test", "test", "test")
	outage := errors.New("storage down")
	pipe := NewMetricsPipeline(MetricsPipelineConfig{Metrics: registry}, func(context.Context, []telemetry.MetricDataPoint) error { return outage })
	pipe.Start()
	defer func() { _ = pipe.Shutdown(context.Background()) }()
	if _, _, err := pipe.SubmitMetrics(context.Background(), make([]telemetry.MetricDataPoint, 2)); !errors.Is(err, outage) || errors.Is(err, ErrUnavailable) {
		t.Fatalf("storage failure = %v, want only the storage error", err)
	}
	for _, unwanted := range []string{"tracepilot_rejected_records_total{", "tracepilot_ingested_records_total{"} {
		if body := scrape(t, registry); strings.Contains(body, unwanted) {
			t.Fatalf("storage failure reported %s:\n%s", unwanted, body)
		}
	}
}

func TestRecordsCutOffByShutdownAreUnavailableNotAStorageFailure(t *testing.T) {
	expired, cancel := context.WithCancel(context.Background())
	cancel()
	started := make(chan struct{}, 1)
	blockUntilStopped := func(ctx context.Context) error {
		started <- struct{}{}
		<-ctx.Done()
		return errors.New("connection reset")
	}
	result := make(chan error, 1)

	events := New(Config{QueueSize: 4, QueueMaxBytes: 1 << 20, BatchSize: 1, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Minute, FlushInterval: time.Millisecond},
		func(ctx context.Context, _ []telemetry.Event) error { return blockUntilStopped(ctx) }, nil)
	events.Start()
	go func() {
		_, _, err := events.Submit(context.Background(), []telemetry.Event{{}})
		result <- err
	}()
	<-started
	_ = events.Shutdown(expired)
	if err := <-result; !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrOverloaded) {
		t.Errorf("events cut off by shutdown = %v, want ErrUnavailable without overload", err)
	}

	points := NewMetricsPipeline(MetricsPipelineConfig{Workers: 1, BatchTimeout: time.Minute},
		func(ctx context.Context, _ []telemetry.MetricDataPoint) error { return blockUntilStopped(ctx) })
	points.Start()
	go func() {
		_, _, err := points.SubmitMetrics(context.Background(), []telemetry.MetricDataPoint{{}})
		result <- err
	}()
	<-started
	_ = points.Shutdown(expired)
	if err := <-result; !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrOverloaded) {
		t.Errorf("points cut off by shutdown = %v, want ErrUnavailable without overload", err)
	}
}
