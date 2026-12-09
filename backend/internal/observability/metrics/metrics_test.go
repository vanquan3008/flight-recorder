package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRuntimeMetricsAreExposed(t *testing.T) {
	registry := New("test", "commit", "time")
	registry.ObserveHTTPRequest("GET", "/api/v1/health", http.StatusOK, 12*time.Millisecond)
	registry.ObserveIncidentDetection(10*time.Millisecond, 1, false)
	registry.ObserveWebhookAttempt("success")
	registry.ObserveWebhookAttempt("unexpected")
	registry.SetIngestionInflight(2)
	registry.ObserveIngestionShutdown("completed")
	registry.ObserveLiveDropped(2)

	body := scrape(t, registry)
	for _, name := range []string{
		`tracepilot_build_info{build_time="time",commit="commit",`,
		"go_goroutines",
		"process_cpu_seconds_total",
		`tracepilot_http_requests_total{method="GET",route="/api/v1/health",status="200"} 1`,
		"tracepilot_incident_detection_runs_total",
		`tracepilot_webhook_delivery_attempts_total{outcome="success"} 1`,
		`tracepilot_webhook_delivery_attempts_total{outcome="other"} 1`,
		"tracepilot_ingestion_inflight_events 2",
		"tracepilot_ingestion_shutdowns_total",
		"tracepilot_live_dropped_events_total 2",
	} {
		if !strings.Contains(body, name) {
			t.Fatalf("metrics response does not contain %q:\n%s", name, body)
		}
	}
}

func TestNegativeValuesAndNilRegistryDoNotPanic(t *testing.T) {
	registry := New("test", "commit", "time")
	registry.ObserveIngested("logs", -5)
	registry.ObserveRejected("logs", "size", -1)
	registry.ObserveLiveDropped(-3)
	registry.ObserveRetention(-time.Second, false)
	registry.ObserveRetentionGroup("telemetry", -2)
	registry.SetIngestionQueueDepth(-1)
	registry.SetIngestionBytes(-9)
	registry.SetIngestionInflight(-2)
	registry.ObserveHTTPRequest("", "", 500, -time.Millisecond)
	registry.ObserveClickHouse("insert", -time.Millisecond, -4, false)

	body := scrape(t, registry)
	if strings.Contains(body, `tracepilot_retention_deleted_records_total{group="telemetry"}`) {
		t.Fatalf("a negative retention count must not be recorded:\n%s", body)
	}
	if !strings.Contains(body, `tracepilot_http_requests_total{method="UNKNOWN",route="unknown",status="500"} 1`) {
		t.Fatalf("empty HTTP labels should fall back safely:\n%s", body)
	}

	for _, current := range []*Registry{nil, {}} {
		current.ObserveHTTPRequest("GET", "/", http.StatusOK, time.Millisecond)
		current.ObserveAuthCache("token", "hit")
		current.ObserveGateWait("read", time.Millisecond)
		current.IncGateActive("read")
		current.DecGateActive("read")
		current.ObserveOTLPRequest("http", "traces", "ok", time.Millisecond)
		current.ObserveIngested("traces", 1)
		current.ObserveRejected("traces", "limit", 1)
		current.ObserveRetryable("traces", "overload", 1)
		current.SetIngestionQueueDepth(1)
		current.SetIngestionBytes(10)
		current.SetIngestionInflight(1)
		current.ObserveIngestionShutdown("completed")
		current.ObserveBatch(time.Millisecond, true)
		current.ObserveRetry()
		current.ObserveAdmissionTimeout()
		current.ObserveLiveDropped(1)
		current.ObserveRetention(time.Millisecond, true)
		current.ObserveRetentionGroup("telemetry", 1)
		current.ObserveIncidentDetection(time.Millisecond, 1, false)
		current.ObserveSpanRollup(1, false)
		current.ObserveWebhookAttempt("success")
		current.SetDatabaseReady(true)
		current.WatchPool(func() PoolSnapshot { return PoolSnapshot{} })
		current.ObservePostgres("select", time.Millisecond, false)
		current.ObserveClickHouseStorage(nil)
		current.ObserveClickHouseReadWait(time.Millisecond)
		current.ObserveClickHouse("query", time.Millisecond, 1, false)
		current.WatchClickHousePool(func() (int, int, int) { return 0, 0, 0 })
		_ = scrape(t, current)
	}
}

func scrape(t *testing.T, registry *Registry) string {
	t.Helper()
	recorder := httptest.NewRecorder()
	registry.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("metrics handler status = %d", recorder.Code)
	}
	return recorder.Body.String()
}
