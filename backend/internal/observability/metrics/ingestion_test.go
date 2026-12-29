package metrics

import (
	"strings"
	"sync"
	"testing"
	"time"
)

func TestIngestionAndOTLPMetrics(t *testing.T) {
	registry := New("test", "commit", "time")
	registry.ObserveOTLPRequest("http", "traces", "ok", 10*time.Millisecond)
	registry.ObserveOTLPRequest("", "", "", -time.Millisecond)
	registry.ObserveIngested("logs", 12)
	registry.ObserveIngested("", -1)
	registry.ObserveRejected("metrics", "validation", 3)
	registry.ObserveRejected("", "", -2)
	registry.ObserveRetryable("traces", "overload", 6)
	registry.ObserveRetryable("", "", -2)
	registry.SetIngestionQueueDepth(5)
	registry.SetIngestionBytes(2048)
	registry.SetIngestionInflight(7)
	registry.ObserveIngestionShutdown("completed")
	registry.ObserveIngestionShutdown("unknown")
	registry.ObserveBatch(30*time.Millisecond, true)
	registry.ObserveRetry()
	registry.ObserveAdmissionTimeout()
	registry.ObserveLiveDropped(4)
	registry.AddMetricsQueueDepth(9)
	registry.ObserveMetricsDropped(3)
	registry.ObserveMetricsBatch(15*time.Millisecond, true)
	registry.ObserveMetricsRetry()

	body := scrape(t, registry)
	for _, want := range []string{
		`tracepilot_otlp_requests_total{outcome="ok",signal="traces",transport="http"} 1`,
		`tracepilot_otlp_requests_total{outcome="other",signal="other",transport="other"} 1`,
		`tracepilot_otlp_request_duration_seconds_count{signal="traces",transport="http"} 1`,
		`tracepilot_ingested_records_total{signal="logs"} 12`,
		`tracepilot_rejected_records_total{reason="validation",signal="metrics"} 3`,
		`tracepilot_retryable_records_total{reason="overload",signal="traces"} 6`,
		`tracepilot_ingestion_queue_depth 5`,
		`tracepilot_ingestion_inflight_bytes 2048`,
		`tracepilot_ingestion_inflight_events 7`,
		`tracepilot_ingestion_shutdowns_total{outcome="completed"} 1`,
		`tracepilot_ingestion_shutdowns_total{outcome="other"} 1`,
		`tracepilot_event_batch_duration_seconds_count 1`,
		`tracepilot_event_storage_errors_total 1`,
		`tracepilot_ingestion_retries_total 1`,
		`tracepilot_ingestion_admission_timeouts_total 1`,
		`tracepilot_live_dropped_events_total 4`,
		`tracepilot_metrics_queue_depth 9`,
		`tracepilot_metrics_dropped_points_total 3`,
		`tracepilot_metrics_batch_duration_seconds_count 1`,
		`tracepilot_metrics_storage_errors_total 1`,
		`tracepilot_metrics_ingestion_retries_total 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q:\n%s", want, body)
		}
	}
}

func TestConcurrentIngestionDeltasBalance(t *testing.T) {
	registry := New("test", "commit", "time")
	var workers sync.WaitGroup
	for range 16 {
		workers.Go(func() {
			for range 100 {
				registry.AddIngestionBytes(512)
				registry.AddIngestionInflight(2)
				registry.AddIngestionQueueDepth(2)
				registry.AddIngestionQueueDepth(-2)
				registry.AddIngestionInflight(-2)
				registry.AddIngestionBytes(-512)
			}
		})
	}
	workers.Wait()
	body := scrape(t, registry)
	for _, name := range []string{"queue_depth", "inflight_bytes", "inflight_events"} {
		if !strings.Contains(body, "tracepilot_ingestion_"+name+" 0\n") {
			t.Errorf("unbalanced %s", name)
		}
	}
}
