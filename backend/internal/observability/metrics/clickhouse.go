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

	// Counts the total number of records successfully
	// inserted into ClickHouse.
	inserted prometheus.Counter

	// Measures the time spent waiting to acquire a ClickHouse read slot.
	readWait prometheus.Histogram

	// Tracks the number of active rows stored in each telemetry table at the last retention sweep.
	// Label: table.
	storageRows *prometheus.GaugeVec

	// Tracks the disk space occupied by active data parts in each telemetry table, measured in bytes.
	// Label: table.
	storageBytes *prometheus.GaugeVec

	// Tracks the number of active data parts in each telemetry table at the last retention sweep.
	// Label: table.
	storageParts *prometheus.GaugeVec
}

func newClickHouseMetrics(registry prometheus.Registerer) clickHouseMetrics {
	metrics := clickHouseMetrics{
		storageRows:  prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "tracepilot", Name: "clickhouse_storage_rows", Help: "Active telemetry rows at the last retention sweep."}, []string{"table"}),
		storageBytes: prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "tracepilot", Name: "clickhouse_storage_bytes", Help: "Active telemetry bytes on disk at the last retention sweep."}, []string{"table"}),
		storageParts: prometheus.NewGaugeVec(prometheus.GaugeOpts{Namespace: "tracepilot", Name: "clickhouse_storage_parts", Help: "Active telemetry parts at the last retention sweep."}, []string{"table"}),
		readWait:     prometheus.NewHistogram(prometheus.HistogramOpts{Namespace: "tracepilot", Name: "clickhouse_read_wait_seconds", Help: "Time waiting for a ClickHouse read slot.", Buckets: prometheus.DefBuckets}),
		operations: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "tracepilot", Name: "clickhouse_operations_total", Help: "ClickHouse queries, statements and inserts by outcome.",
		}, []string{"operation", "outcome"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "tracepilot",
			Name:      "clickhouse_operation_duration_seconds",
			Help:      "ClickHouse operation latency, including reading the result.",
			Buckets:   prometheus.DefBuckets,
		}, []string{"operation"}),
		inserted: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "tracepilot", Name: "clickhouse_inserted_records_total", Help: "Rows in batches ClickHouse confirmed.",
		}),
	}
	registry.MustRegister(metrics.operations, metrics.duration, metrics.inserted, metrics.readWait, metrics.storageRows, metrics.storageBytes, metrics.storageParts)
	return metrics
}

func (registry *Registry) ObserveClickHouseStorage(usage []query.StorageUsage) {
	registry.clickHouse.storageRows.Reset()
	registry.clickHouse.storageBytes.Reset()
	registry.clickHouse.storageParts.Reset()
	for _, table := range usage {
		registry.clickHouse.storageRows.WithLabelValues(table.Table).Set(float64(table.Rows))
		registry.clickHouse.storageBytes.WithLabelValues(table.Table).Set(float64(table.Bytes))
		registry.clickHouse.storageParts.WithLabelValues(table.Table).Set(float64(table.Parts))
	}
}

func (registry *Registry) ObserveClickHouseReadWait(duration time.Duration) {
	registry.clickHouse.readWait.Observe(duration.Seconds())
}

// ObserveClickHouse records one operation. rows counts the rows an insert sent or a query read.
func (registry *Registry) ObserveClickHouse(operation string, duration time.Duration, rows int, failed bool) {
	outcome := "ok"
	if failed {
		outcome = "error"
	}
	registry.clickHouse.operations.WithLabelValues(operation, outcome).Inc()
	registry.clickHouse.duration.WithLabelValues(operation).Observe(duration.Seconds())
	if operation == "insert" && !failed {
		registry.clickHouse.inserted.Add(float64(rows))
	}
}

var clickHousePool = prometheus.NewDesc("tracepilot_clickhouse_pool_connections", "ClickHouse pool connections by state.", []string{"state"}, nil)

type clickHousePoolCollector struct {
	stats func() (acquired, idle, limit int)
}

// WatchClickHousePool exposes the pool. The reading is taken only when Prometheus scrapes.
func (registry *Registry) WatchClickHousePool(stats func() (acquired, idle, limit int)) {
	registry.prometheusRegistry.MustRegister(clickHousePoolCollector{stats: stats})
}

func (clickHousePoolCollector) Describe(descriptions chan<- *prometheus.Desc) {
	descriptions <- clickHousePool
}

func (collector clickHousePoolCollector) Collect(samples chan<- prometheus.Metric) {
	acquired, idle, limit := collector.stats()
	samples <- prometheus.MustNewConstMetric(clickHousePool, prometheus.GaugeValue, float64(acquired), "acquired")
	samples <- prometheus.MustNewConstMetric(clickHousePool, prometheus.GaugeValue, float64(idle), "idle")
	samples <- prometheus.MustNewConstMetric(clickHousePool, prometheus.GaugeValue, float64(limit), "max")
}
