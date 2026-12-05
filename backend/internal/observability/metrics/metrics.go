package metrics

import (
	"net/http"
	"runtime"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const metricNamespace = "tracepilot"

var dbLatencyBuckets = []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// Registry owns all TracePilot Prometheus collectors and exposes safe observer
// methods across subsystems.
type Registry struct {
	prometheusRegistry *prometheus.Registry
	http               httpMetrics
	ingestion          ingestionMetrics
	workers            workerMetrics
	clickHouse         clickHouseMetrics
	postgres           postgresMetrics
}

type metricSpec struct {
	Name    string
	Help    string
	Labels  []string
	Buckets []float64
}

func (spec metricSpec) histogramBuckets() []float64 {
	if len(spec.Buckets) > 0 {
		return spec.Buckets
	}
	return prometheus.DefBuckets
}

// New constructs a Registry with runtime, process, build_info, and all
// application collectors registered.
func New(version, commit, buildTime string) *Registry {
	prometheusRegistry := prometheus.NewRegistry()
	buildInfo := newGaugeVec(metricSpec{
		Name:   "build_info",
		Help:   "TracePilot build and runtime information.",
		Labels: []string{"version", "commit", "build_time", "go_version"},
	})
	prometheusRegistry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		buildInfo,
	)
	buildInfo.WithLabelValues(version, commit, buildTime, runtime.Version()).Set(1)

	return &Registry{
		prometheusRegistry: prometheusRegistry,
		http:               newHTTPMetrics(prometheusRegistry),
		ingestion:          newIngestionMetrics(prometheusRegistry),
		workers:            newWorkerMetrics(prometheusRegistry),
		clickHouse:         newClickHouseMetrics(prometheusRegistry),
		postgres:           newPostgresMetrics(prometheusRegistry),
	}
}

// Handler returns an HTTP handler serving the Prometheus metrics exposition format.
func (registry *Registry) Handler() http.Handler {
	if registry == nil || registry.prometheusRegistry == nil {
		return promhttp.HandlerFor(prometheus.NewRegistry(), promhttp.HandlerOpts{})
	}
	return promhttp.HandlerFor(registry.prometheusRegistry, promhttp.HandlerOpts{})
}

func newCounter(spec metricSpec) prometheus.Counter {
	return prometheus.NewCounter(prometheus.CounterOpts{Namespace: metricNamespace, Name: spec.Name, Help: spec.Help})
}

func newCounterVec(spec metricSpec) *prometheus.CounterVec {
	return prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: metricNamespace, Name: spec.Name, Help: spec.Help}, spec.Labels)
}

func newGauge(spec metricSpec) prometheus.Gauge {
	return prometheus.NewGauge(prometheus.GaugeOpts{Namespace: metricNamespace, Name: spec.Name, Help: spec.Help})
}

func newGaugeVec(spec metricSpec) *prometheus.GaugeVec {
	return prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: metricNamespace, Name: spec.Name, Help: spec.Help}, spec.Labels)
}

func newHistogram(spec metricSpec) prometheus.Histogram {
	return prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: metricNamespace, Name: spec.Name, Help: spec.Help, Buckets: spec.histogramBuckets()})
}

func newHistogramVec(spec metricSpec) *prometheus.HistogramVec {
	return prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: metricNamespace, Name: spec.Name, Help: spec.Help, Buckets: spec.histogramBuckets()}, spec.Labels)
}

func newDesc(spec metricSpec) *prometheus.Desc {
	return prometheus.NewDesc(prometheus.BuildFQName(metricNamespace, "", spec.Name), spec.Help, spec.Labels, nil)
}

func outcomeLabel(failed bool) string {
	if failed {
		return "error"
	}
	return "ok"
}

func observeDuration(observer prometheus.Observer, duration time.Duration) {
	observer.Observe(max(duration, 0).Seconds())
}

func observePositive(counter prometheus.Counter, delta int) {
	if delta > 0 {
		counter.Add(float64(delta))
	}
}

func observePositiveVec(vec *prometheus.CounterVec, delta int, labels ...string) {
	if delta > 0 {
		vec.WithLabelValues(labels...).Add(float64(delta))
	}
}

func observePositiveVecInt64(vec *prometheus.CounterVec, delta int64, labels ...string) {
	if delta > 0 {
		vec.WithLabelValues(labels...).Add(float64(delta))
	}
}

func nonEmptyOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
