package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Counts PostgreSQL operations by type and outcome.
// Labels: operation (select, insert, update, delete, batch, exec), outcome (ok, error).
type postgresMetrics struct {
	ready      prometheus.Gauge
	operations *prometheus.CounterVec
	duration   *prometheus.HistogramVec
}

func newPostgresMetrics(registry prometheus.Registerer) postgresMetrics {
	group := postgresMetrics{
		ready: newGauge(metricSpec{
			Name: "database_ready",
			Help: "Whether PostgreSQL passed the latest readiness check.",
		}),
		operations: newCounterVec(metricSpec{
			Name:   "postgres_operations_total",
			Help:   "PostgreSQL queries, statements and batches by outcome.",
			Labels: []string{"operation", "outcome"},
		}),
		duration: newHistogramVec(metricSpec{
			Name:    "postgres_operation_duration_seconds",
			Help:    "PostgreSQL operation execution duration in seconds.",
			Buckets: dbLatencyBuckets,
			Labels:  []string{"operation"},
		}),
	}
	registry.MustRegister(group.ready, group.operations, group.duration)
	return group
}

// SetDatabaseReady updates whether PostgreSQL passed the latest readiness probe.
func (registry *Registry) SetDatabaseReady(ready bool) {
	if registry == nil || registry.postgres.ready == nil {
		return
	}
	if ready {
		registry.postgres.ready.Set(1)
		return
	}
	registry.postgres.ready.Set(0)
}

// ObservePostgres records one PostgreSQL operation timing and outcome.
func (registry *Registry) ObservePostgres(operation string, duration time.Duration, failed bool) {
	if registry == nil || registry.postgres.operations == nil {
		return
	}
	switch operation {
	case "select", "insert", "update", "delete", "batch", "exec":
	default:
		operation = "exec"
	}
	registry.postgres.operations.WithLabelValues(operation, outcomeLabel(failed)).Inc()
	observeDuration(registry.postgres.duration.WithLabelValues(operation), duration)
}

// PoolSnapshot is a point-in-time reading of a database connection pool.
type PoolSnapshot struct {
	Acquired int32 // connections checked out right now
	Idle     int32
	Max      int32
	// EmptyAcquires counts checkouts that had to wait because no connection was
	// free; with AcquireWait it is the direct measure of pool saturation.
	EmptyAcquires int64
	AcquireWait   time.Duration
}

// WatchPool exposes a pool's saturation. The snapshot is read only when
// Prometheus scrapes, so it adds nothing to the request path.
func (registry *Registry) WatchPool(snapshot func() PoolSnapshot) {
	if registry == nil || registry.prometheusRegistry == nil || snapshot == nil {
		return
	}
	registry.prometheusRegistry.MustRegister(poolCollector{snapshot: snapshot})
}

type poolCollector struct{ snapshot func() PoolSnapshot }

var (
	poolConnections = newDesc(metricSpec{
		Name:   "db_pool_connections",
		Help:   "Database pool connections by state.",
		Labels: []string{"state"},
	})
	poolEmpty = newDesc(metricSpec{
		Name: "db_pool_empty_acquires_total",
		Help: "Connection checkouts that waited because the pool had none free.",
	})
	poolWait = newDesc(metricSpec{
		Name: "db_pool_acquire_wait_seconds_total",
		Help: "Total time spent waiting for a free database connection.",
	})
)

func (poolCollector) Describe(descriptions chan<- *prometheus.Desc) {
	descriptions <- poolConnections
	descriptions <- poolEmpty
	descriptions <- poolWait
}

func (collector poolCollector) Collect(samples chan<- prometheus.Metric) {
	reading := collector.snapshot()
	samples <- prometheus.MustNewConstMetric(poolConnections, prometheus.GaugeValue, float64(max(reading.Acquired, 0)), "acquired")
	samples <- prometheus.MustNewConstMetric(poolConnections, prometheus.GaugeValue, float64(max(reading.Idle, 0)), "idle")
	samples <- prometheus.MustNewConstMetric(poolConnections, prometheus.GaugeValue, float64(max(reading.Max, 0)), "max")
	samples <- prometheus.MustNewConstMetric(poolEmpty, prometheus.CounterValue, float64(max(reading.EmptyAcquires, 0)))
	samples <- prometheus.MustNewConstMetric(poolWait, prometheus.CounterValue, max(reading.AcquireWait, 0).Seconds())
}
