package metrics

import (
	"strings"
	"testing"
	"time"
)

func TestWorkerMetricsRetentionDetectionRollupAndWebhooks(t *testing.T) {
	registry := New("test", "commit", "time")
	registry.ObserveRetention(45*time.Millisecond, true)
	registry.ObserveRetentionGroup("incidents", 80)
	registry.ObserveRetentionGroup("", 5)
	registry.ObserveRetentionGroup("metrics", -3)
	registry.ObserveIncidentDetection(12*time.Millisecond, 2, false)
	registry.ObserveIncidentDetection(8*time.Millisecond, 0, false)
	registry.ObserveIncidentDetection(5*time.Millisecond, 1, true)
	registry.ObserveSpanRollup(6, false)
	registry.ObserveSpanRollup(0, true)
	registry.ObserveWebhookAttempt("success")
	registry.ObserveWebhookAttempt("failure")
	registry.ObserveWebhookAttempt("claim_error")
	registry.ObserveWebhookAttempt("bogus")

	body := scrape(t, registry)
	for _, want := range []string{
		`tracepilot_retention_errors_total 1`,
		`tracepilot_retention_duration_seconds_count 1`,
		`tracepilot_retention_deleted_records_total{group="incidents"} 80`,
		`tracepilot_retention_deleted_records_total{group="other"} 5`,
		`tracepilot_incident_detection_runs_total{outcome="detected"} 1`,
		`tracepilot_incident_detection_runs_total{outcome="empty"} 1`,
		`tracepilot_incident_detection_runs_total{outcome="error"} 1`,
		`tracepilot_span_rollup_minutes_total 6`,
		`tracepilot_span_rollup_runs_total{outcome="ok"} 1`,
		`tracepilot_span_rollup_runs_total{outcome="error"} 1`,
		`tracepilot_webhook_delivery_attempts_total{outcome="success"} 1`,
		`tracepilot_webhook_delivery_attempts_total{outcome="failure"} 1`,
		`tracepilot_webhook_delivery_attempts_total{outcome="claim_error"} 1`,
		`tracepilot_webhook_delivery_attempts_total{outcome="other"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q:\n%s", want, body)
		}
	}
}
