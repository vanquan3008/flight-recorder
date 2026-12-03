package metrics

import (
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type httpMetrics struct {
	requests          *prometheus.CounterVec
	duration          *prometheus.HistogramVec
	authCacheRequests *prometheus.CounterVec
	gateWaitDuration  *prometheus.HistogramVec
	gateActiveSlots   *prometheus.GaugeVec
}

func newHTTPMetrics(registry prometheus.Registerer) httpMetrics {
	group := httpMetrics{
		requests: newCounterVec(metricSpec{
			Name:   "http_requests_total",
			Help:   "Management HTTP requests completed.",
			Labels: []string{"method", "route", "status"},
		}),
		duration: newHistogramVec(metricSpec{
			Name:   "http_request_duration_seconds",
			Help:   "Management HTTP request duration.",
			Labels: []string{"method", "route"},
		}),
		authCacheRequests: newCounterVec(metricSpec{
			Name:   "auth_cache_requests_total",
			Help:   "In-memory authentication and identity cache lookups.",
			Labels: []string{"kind", "result"},
		}),
		gateWaitDuration: newHistogramVec(metricSpec{
			Name:    "concurrency_gate_wait_seconds",
			Help:    "Duration requests waited for a concurrency gate slot.",
			Buckets: []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1},
			Labels:  []string{"gate"},
		}),
		gateActiveSlots: newGaugeVec(metricSpec{
			Name:   "concurrency_gate_active_slots",
			Help:   "Active concurrency slots held by in-flight requests.",
			Labels: []string{"gate"},
		}),
	}
	registry.MustRegister(group.requests, group.duration, group.authCacheRequests, group.gateWaitDuration, group.gateActiveSlots)
	return group
}

// ObserveHTTPRequest records HTTP request count and latency using bounded route labels.
func (registry *Registry) ObserveHTTPRequest(method, route string, statusCode int, duration time.Duration) {
	if registry == nil || registry.http.requests == nil {
		return
	}
	method = nonEmptyOr(method, "UNKNOWN")
	route = nonEmptyOr(route, "unknown")
	registry.http.requests.WithLabelValues(method, route, statusLabel(statusCode)).Inc()
	observeDuration(registry.http.duration.WithLabelValues(method, route), duration)
}

var commonStatusLabels = map[int]string{
	200: "200", 201: "201", 204: "204",
	301: "301", 302: "302", 304: "304",
	400: "400", 401: "401", 403: "403", 404: "404", 409: "409", 413: "413", 422: "422", 429: "429",
	500: "500", 502: "502", 503: "503", 504: "504",
}

func statusLabel(code int) string {
	if label, ok := commonStatusLabels[code]; ok {
		return label
	}
	return strconv.Itoa(code)
}

func (registry *Registry) ObserveAuthCache(kind, result string) {
	if registry == nil || registry.http.authCacheRequests == nil {
		return
	}
	registry.http.authCacheRequests.WithLabelValues(nonEmptyOr(kind, "other"), nonEmptyOr(result, "other")).Inc()
}

func (registry *Registry) ObserveGateWait(gate string, duration time.Duration) {
	if registry == nil || registry.http.gateWaitDuration == nil {
		return
	}
	observeDuration(registry.http.gateWaitDuration.WithLabelValues(nonEmptyOr(gate, "default")), duration)
}

func (registry *Registry) IncGateActive(gate string) {
	if registry == nil || registry.http.gateActiveSlots == nil {
		return
	}
	registry.http.gateActiveSlots.WithLabelValues(nonEmptyOr(gate, "default")).Inc()
}

func (registry *Registry) DecGateActive(gate string) {
	if registry == nil || registry.http.gateActiveSlots == nil {
		return
	}
	registry.http.gateActiveSlots.WithLabelValues(nonEmptyOr(gate, "default")).Dec()
}
