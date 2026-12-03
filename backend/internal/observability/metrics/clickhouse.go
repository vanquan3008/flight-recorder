package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/vanquan3008/tracepilot/internal/query"
)

type clickHouseMetrics struct {
	// Counts ClickHouse operations by type and outcome.
	// Labels: operation (query, exec, insert), outcome (ok, error).
	operations *prometheus.CounterVec

	// Measures ClickHouse operation latency in seconds, including the time spent reading query results.
	// Label: operation (query, exec, insert).
	duration *prometheus.HistogramVec

	// Counts the total number of records successfully inserted into ClickHouse.
	inserted prometheus.Counter

	// Measures the time spent waiting to acquire a ClickHouse read slot.
	readWait prometheus.Histogram

	// Tracks active rows, bytes on disk, and active parts per telemetry table at the last retention sweep.
	storageRows  *prometheus.GaugeVec
	storageBytes *prometheus.GaugeVec
	storageParts *prometheus.GaugeVec
}

func newClickHouseMetrics(registry prometheus.Registerer) clickHouseMetrics {
	group := clickHouseMetrics{
		storageRows: newGaugeVec(metricSpec{
			Name:   "clickhouse_storage_rows",
			Help:   "Active telemetry rows at the last retention sweep.",
			Labels: []string{"table"},
		}),
		storageBytes: newGaugeVec(metricSpec{
			Name:   "clickhouse_storage_bytes",
			Help:   "Active telemetry bytes on disk at the last retention sweep.",
			Labels: []string{"table"},
		}),
		storageParts: newGaugeVec(metricSpec{
			Name:   "clickhouse_storage_parts",
			Help:   "Active telemetry parts at the last retention sweep.",
			Labels: []string{"table"},
		}),
		readWait: newHistogram(metricSpec{
			Name:    "clickhouse_read_wait_seconds",
			Help:    "Time waiting for a ClickHouse read slot.",
			Buckets: dbLatencyBuckets,
		}),
		operations: newCounterVec(metricSpec{
			Name:   "clickhouse_operations_total",
			Help:   "ClickHouse queries, statements and inserts by outcome.",
			Labels: []string{"operation", "outcome"},
		}),
		duration: newHistogramVec(metricSpec{
			Name:    "clickhouse_operation_duration_seconds",
			Help:    "ClickHouse operation latency, including reading the result.",
			Buckets: dbLatencyBuckets,
			Labels:  []string{"operation"},
		}),
		inserted: newCounter(metricSpec{
			Name: "clickhouse_inserted_records_total",
			Help: "Rows in batches ClickHouse confirmed.",
		}),
	}
	registry.MustRegister(group.operations, group.duration, group.inserted, group.readWait, group.storageRows, group.storageBytes, group.storageParts)
	return group
}

func (registry *Registry) ObserveClickHouseStorage(usage []query.StorageUsage) {
	if registry == nil || registry.clickHouse.storageRows == nil {
		return
	}
	registry.clickHouse.storageRows.Reset()
	registry.clickHouse.storageBytes.Reset()
	registry.clickHouse.storageParts.Reset()
	for _, table := range usage {
		if table.Table == "" {
			continue
		}
		registry.clickHouse.storageRows.WithLabelValues(table.Table).Set(float64(max(table.Rows, 0)))
		registry.clickHouse.storageBytes.WithLabelValues(table.Table).Set(float64(max(table.Bytes, 0)))
		registry.clickHouse.storageParts.WithLabelValues(table.Table).Set(float64(max(table.Parts, 0)))
	}
}

func (registry *Registry) ObserveClickHouseReadWait(duration time.Duration) {
	if registry == nil || registry.clickHouse.readWait == nil {
		return
	}
	observeDuration(registry.clickHouse.readWait, duration)
}

// ObserveClickHouse records one operation. rows counts the rows an insert sent or a query read.
func (registry *Registry) ObserveClickHouse(operation string, duration time.Duration, rows int, failed bool) {
	if registry == nil || registry.clickHouse.operations == nil {
		return
	}
	switch operation {
	case "query", "exec", "insert":
	default:
		operation = "other"
	}
	registry.clickHouse.operations.WithLabelValues(operation, outcomeLabel(failed)).Inc()
	observeDuration(registry.clickHouse.duration.WithLabelValues(operation), duration)
	if operation == "insert" && !failed {
		observePositive(registry.clickHouse.inserted, rows)
	}
}

var clickHousePool = newDesc(metricSpec{
	Name:   "clickhouse_pool_connections",
	Help:   "ClickHouse pool connections by state.",
	Labels: []string{"state"},
})

type clickHousePoolCollector struct {
	stats func() (acquired, idle, limit int)
}

// WatchClickHousePool exposes the pool. The reading is taken only when Prometheus scrapes.
func (registry *Registry) WatchClickHousePool(stats func() (acquired, idle, limit int)) {
	if registry == nil || registry.prometheusRegistry == nil || stats == nil {
		return
	}
	registry.prometheusRegistry.MustRegister(clickHousePoolCollector{stats: stats})
}

func (clickHousePoolCollector) Describe(descriptions chan<- *prometheus.Desc) {
	descriptions <- clickHousePool
}

func (collector clickHousePoolCollector) Collect(samples chan<- prometheus.Metric) {
	acquired, idle, limit := collector.stats()
	samples <- prometheus.MustNewConstMetric(clickHousePool, prometheus.GaugeValue, float64(max(acquired, 0)), "acquired")
	samples <- prometheus.MustNewConstMetric(clickHousePool, prometheus.GaugeValue, float64(max(idle, 0)), "idle")
	samples <- prometheus.MustNewConstMetric(clickHousePool, prometheus.GaugeValue, float64(max(limit, 0)), "max")
}
