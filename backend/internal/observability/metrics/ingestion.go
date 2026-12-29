package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type ingestionMetrics struct {
	ingestedRecords   *prometheus.CounterVec
	rejectedRecords   *prometheus.CounterVec
	retryableRecords  *prometheus.CounterVec
	queueDepth        prometheus.Gauge
	inflightBytes     prometheus.Gauge
	inflightEvents    prometheus.Gauge
	shutdowns         *prometheus.CounterVec
	batchDuration     prometheus.Histogram
	storageErrors     prometheus.Counter
	retries           prometheus.Counter
	admissionTimeouts    prometheus.Counter
	otlpRequests         *prometheus.CounterVec
	otlpDuration         *prometheus.HistogramVec
	liveDropped          prometheus.Counter
	metricsQueueDepth    prometheus.Gauge
	metricsDropped       prometheus.Counter
	metricsBatchDuration prometheus.Histogram
	metricsStorageErrors prometheus.Counter
	metricsRetries       prometheus.Counter
}

func newIngestionMetrics(registry prometheus.Registerer) ingestionMetrics {
	group := ingestionMetrics{
		ingestedRecords: newCounterVec(metricSpec{
			Name:   "ingested_records_total",
			Help:   "OTLP records committed to storage. A resent request counts its records again.",
			Labels: []string{"signal"},
		}),
		rejectedRecords: newCounterVec(metricSpec{
			Name:   "rejected_records_total",
			Help:   "OTLP records rejected permanently, which the exporter must not resend.",
			Labels: []string{"signal", "reason"},
		}),
		retryableRecords: newCounterVec(metricSpec{
			Name:   "retryable_records_total",
			Help:   "OTLP records in requests that failed temporarily, which the exporter is expected to resend.",
			Labels: []string{"signal", "reason"},
		}),
		queueDepth: newGauge(metricSpec{
			Name: "ingestion_queue_depth",
			Help: "Events currently waiting in the bounded ingestion queue.",
		}),
		inflightBytes: newGauge(metricSpec{
			Name: "ingestion_inflight_bytes",
			Help: "Estimated bytes admitted but not yet acknowledged by event storage.",
		}),
		inflightEvents: newGauge(metricSpec{
			Name: "ingestion_inflight_events",
			Help: "Events admitted to ingestion but not yet acknowledged by storage.",
		}),
		shutdowns: newCounterVec(metricSpec{
			Name:   "ingestion_shutdowns_total",
			Help:   "Ingestion shutdown drain outcomes.",
			Labels: []string{"outcome"},
		}),
		batchDuration: newHistogram(metricSpec{
			Name: "event_batch_duration_seconds",
			Help: "Event batch commit latency across ClickHouse and PostgreSQL.",
		}),
		storageErrors: newCounter(metricSpec{
			Name: "event_storage_errors_total",
			Help: "Event batch persistence failures after bounded retries.",
		}),
		retries: newCounter(metricSpec{
			Name: "ingestion_retries_total",
			Help: "Retries attempted for failed event batch persistence.",
		}),
		admissionTimeouts: newCounter(metricSpec{
			Name: "ingestion_admission_timeouts_total",
			Help: "Ingestion submissions that exceeded the bounded admission timeout.",
		}),
		otlpRequests: newCounterVec(metricSpec{
			Name:   "otlp_requests_total",
			Help:   "OTLP export requests completed.",
			Labels: []string{"transport", "signal", "outcome"},
		}),
		otlpDuration: newHistogramVec(metricSpec{
			Name:   "otlp_request_duration_seconds",
			Help:   "OTLP export request duration.",
			Labels: []string{"transport", "signal"},
		}),
		liveDropped: newCounter(metricSpec{
			Name: "live_dropped_events_total",
			Help: "Live preview events skipped for slow subscribers.",
		}),
		metricsQueueDepth: newGauge(metricSpec{
			Name: "metrics_queue_depth",
			Help: "Metric data points currently admitted to the bounded metrics pipeline.",
		}),
		metricsDropped: newCounter(metricSpec{
			Name: "metrics_dropped_points_total",
			Help: "Metric data points refused because the metrics pipeline was full.",
		}),
		metricsBatchDuration: newHistogram(metricSpec{
			Name: "metrics_batch_duration_seconds",
			Help: "Metrics batch commit latency in ClickHouse.",
		}),
		metricsStorageErrors: newCounter(metricSpec{
			Name: "metrics_storage_errors_total",
			Help: "Metrics batch persistence failures after bounded retries.",
		}),
		metricsRetries: newCounter(metricSpec{
			Name: "metrics_ingestion_retries_total",
			Help: "Retries attempted for failed metrics batch persistence.",
		}),
	}
	registry.MustRegister(
		group.ingestedRecords, group.rejectedRecords, group.retryableRecords, group.queueDepth,
		group.inflightBytes, group.inflightEvents, group.shutdowns, group.batchDuration, group.storageErrors,
		group.retries, group.admissionTimeouts, group.otlpRequests, group.otlpDuration,
		group.liveDropped,
		group.metricsQueueDepth, group.metricsDropped, group.metricsBatchDuration,
		group.metricsStorageErrors, group.metricsRetries,
	)
	return group
}

func (registry *Registry) ObserveOTLPRequest(transport, signal, outcome string, duration time.Duration) {
	if registry == nil || registry.ingestion.otlpRequests == nil {
		return
	}
	transport = nonEmptyOr(transport, "other")
	signal = nonEmptyOr(signal, "other")
	outcome = nonEmptyOr(outcome, "other")
	registry.ingestion.otlpRequests.WithLabelValues(transport, signal, outcome).Inc()
	observeDuration(registry.ingestion.otlpDuration.WithLabelValues(transport, signal), duration)
}

func (registry *Registry) ObserveIngested(signal string, count int) {
	if registry == nil || registry.ingestion.ingestedRecords == nil {
		return
	}
	observePositiveVec(registry.ingestion.ingestedRecords, count, nonEmptyOr(signal, "other"))
}

func (registry *Registry) ObserveRejected(signal, reason string, count int) {
	if registry == nil || registry.ingestion.rejectedRecords == nil {
		return
	}
	observePositiveVec(registry.ingestion.rejectedRecords, count, nonEmptyOr(signal, "other"), nonEmptyOr(reason, "other"))
}

// Apply deltas so concurrent admissions and completions cannot publish stale snapshots.
func (registry *Registry) AddIngestionQueueDepth(delta int) {
	if registry != nil && registry.ingestion.queueDepth != nil {
		registry.ingestion.queueDepth.Add(float64(delta))
	}
}

func (registry *Registry) AddIngestionBytes(delta int64) {
	if registry != nil && registry.ingestion.inflightBytes != nil {
		registry.ingestion.inflightBytes.Add(float64(delta))
	}
}

func (registry *Registry) AddIngestionInflight(delta int64) {
	if registry != nil && registry.ingestion.inflightEvents != nil {
		registry.ingestion.inflightEvents.Add(float64(delta))
	}
}

func (registry *Registry) ObserveRetryable(signal, reason string, count int) {
	if registry == nil || registry.ingestion.retryableRecords == nil {
		return
	}
	observePositiveVec(registry.ingestion.retryableRecords, count, nonEmptyOr(signal, "other"), nonEmptyOr(reason, "other"))
}

func (registry *Registry) SetIngestionQueueDepth(depth int) {
	if registry == nil || registry.ingestion.queueDepth == nil {
		return
	}
	registry.ingestion.queueDepth.Set(float64(max(depth, 0)))
}

func (registry *Registry) SetIngestionBytes(bytes int64) {
	if registry == nil || registry.ingestion.inflightBytes == nil {
		return
	}
	registry.ingestion.inflightBytes.Set(float64(max(bytes, 0)))
}

func (registry *Registry) SetIngestionInflight(count int64) {
	if registry == nil || registry.ingestion.inflightEvents == nil {
		return
	}
	registry.ingestion.inflightEvents.Set(float64(max(count, 0)))
}

func (registry *Registry) ObserveIngestionShutdown(outcome string) {
	if registry == nil || registry.ingestion.shutdowns == nil {
		return
	}
	switch outcome {
	case "completed", "timeout":
	default:
		outcome = "other"
	}
	registry.ingestion.shutdowns.WithLabelValues(outcome).Inc()
}

func (registry *Registry) ObserveBatch(duration time.Duration, failed bool) {
	if registry == nil || registry.ingestion.batchDuration == nil {
		return
	}
	observeDuration(registry.ingestion.batchDuration, duration)
	if failed {
		registry.ingestion.storageErrors.Inc()
	}
}

func (registry *Registry) ObserveRetry() {
	if registry == nil || registry.ingestion.retries == nil {
		return
	}
	registry.ingestion.retries.Inc()
}

func (registry *Registry) ObserveAdmissionTimeout() {
	if registry == nil || registry.ingestion.admissionTimeouts == nil {
		return
	}
	registry.ingestion.admissionTimeouts.Inc()
}

func (registry *Registry) ObserveLiveDropped(count int) {
	if registry == nil || registry.ingestion.liveDropped == nil {
		return
	}
	observePositive(registry.ingestion.liveDropped, count)
}

func (registry *Registry) AddMetricsQueueDepth(delta int64) {
	if registry != nil && registry.ingestion.metricsQueueDepth != nil {
		registry.ingestion.metricsQueueDepth.Add(float64(delta))
	}
}

func (registry *Registry) ObserveMetricsDropped(count int) {
	if registry == nil || registry.ingestion.metricsDropped == nil {
		return
	}
	observePositive(registry.ingestion.metricsDropped, count)
}

func (registry *Registry) ObserveMetricsBatch(duration time.Duration, failed bool) {
	if registry == nil || registry.ingestion.metricsBatchDuration == nil {
		return
	}
	observeDuration(registry.ingestion.metricsBatchDuration, duration)
	if failed {
		registry.ingestion.metricsStorageErrors.Inc()
	}
}

func (registry *Registry) ObserveMetricsRetry() {
	if registry == nil || registry.ingestion.metricsRetries == nil {
		return
	}
	registry.ingestion.metricsRetries.Inc()
}
