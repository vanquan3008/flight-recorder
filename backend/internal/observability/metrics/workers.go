package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type workerMetrics struct {
	retentionByGroup  *prometheus.CounterVec
	retentionErrors   prometheus.Counter
	retentionDuration prometheus.Histogram
	detectionRuns     *prometheus.CounterVec
	detectionDuration prometheus.Histogram
	rollupRuns        *prometheus.CounterVec
	rollupMinutes     prometheus.Counter
	webhookAttempts   *prometheus.CounterVec
}

func newWorkerMetrics(registry prometheus.Registerer) workerMetrics {
	group := workerMetrics{
		retentionByGroup: newCounterVec(metricSpec{
			Name:   "retention_deleted_records_total",
			Help:   "Records deleted by retention cleanup, by data group.",
			Labels: []string{"group"},
		}),
		retentionErrors: newCounter(metricSpec{
			Name: "retention_errors_total",
			Help: "Retention cleanup failures.",
		}),
		retentionDuration: newHistogram(metricSpec{
			Name: "retention_duration_seconds",
			Help: "Retention cleanup duration.",
		}),
		detectionRuns: newCounterVec(metricSpec{
			Name:   "incident_detection_runs_total",
			Help:   "Observability incident detection runs by outcome.",
			Labels: []string{"outcome"},
		}),
		detectionDuration: newHistogram(metricSpec{
			Name: "incident_detection_duration_seconds",
			Help: "Observability incident detection duration.",
		}),
		rollupRuns: newCounterVec(metricSpec{
			Name:   "span_rollup_runs_total",
			Help:   "Span minute rollup refresh passes by outcome.",
			Labels: []string{"outcome"},
		}),
		rollupMinutes: newCounter(metricSpec{
			Name: "span_rollup_minutes_total",
			Help: "Span minute rollups recomputed after new or late spans.",
		}),
		webhookAttempts: newCounterVec(metricSpec{
			Name:   "webhook_delivery_attempts_total",
			Help:   "Outbound webhook delivery attempts by bounded outcome.",
			Labels: []string{"outcome"},
		}),
	}
	registry.MustRegister(
		group.retentionByGroup, group.retentionErrors, group.retentionDuration, group.detectionRuns,
		group.detectionDuration, group.rollupRuns, group.rollupMinutes,
		group.webhookAttempts,
	)
	return group
}

func (registry *Registry) ObserveRetention(duration time.Duration, failed bool) {
	if registry == nil || registry.workers.retentionDuration == nil {
		return
	}
	observeDuration(registry.workers.retentionDuration, duration)
	if failed {
		registry.workers.retentionErrors.Inc()
	}
}

func (registry *Registry) ObserveRetentionGroup(group string, deleted int64) {
	if registry == nil || registry.workers.retentionByGroup == nil {
		return
	}
	observePositiveVecInt64(registry.workers.retentionByGroup, deleted, nonEmptyOr(group, "other"))
}

func (registry *Registry) ObserveIncidentDetection(duration time.Duration, count int, failed bool) {
	if registry == nil || registry.workers.detectionDuration == nil {
		return
	}
	observeDuration(registry.workers.detectionDuration, duration)
	if failed {
		registry.workers.detectionRuns.WithLabelValues("error").Inc()
		return
	}
	if count > 0 {
		registry.workers.detectionRuns.WithLabelValues("detected").Inc()
		return
	}
	registry.workers.detectionRuns.WithLabelValues("empty").Inc()
}

func (registry *Registry) ObserveSpanRollup(minutes int, failed bool) {
	if registry == nil || registry.workers.rollupRuns == nil {
		return
	}
	observePositive(registry.workers.rollupMinutes, minutes)
	registry.workers.rollupRuns.WithLabelValues(outcomeLabel(failed)).Inc()
}

func (registry *Registry) ObserveWebhookAttempt(outcome string) {
	if registry == nil || registry.workers.webhookAttempts == nil {
		return
	}
	switch outcome {
	case "success", "failure", "claim_error":
	default:
		outcome = "other"
	}
	registry.workers.webhookAttempts.WithLabelValues(outcome).Inc()
}
