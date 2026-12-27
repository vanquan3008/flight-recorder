package metrics

import (
	"context"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/vanquan3008/tracepilot/internal/query"
)

const (
	// backupReadTimeout keeps a slow database from stalling the scrape.
	backupReadTimeout = 2 * time.Second
	// backupReadEvery spares the database a query per scrape.
	backupReadEvery = 30 * time.Second
)

var (
	backupLastSuccess = newDesc(metricSpec{
		Name:   "backup_last_success_timestamp_seconds",
		Help:   "When the backup job last reported a successful backup, by store and kind.",
		Labels: []string{"store", "kind"},
	})
	backupSize = newDesc(metricSpec{
		Name:   "backup_size_bytes",
		Help:   "Size of the last successful backup, by store and kind.",
		Labels: []string{"store", "kind"},
	})
)

type backupCollector struct {
	read func(context.Context) ([]query.BackupHeartbeat, error)

	mu     sync.Mutex
	readAt time.Time
	last   []query.BackupHeartbeat
}

// WatchBackups exposes what the backup job reported. While the database cannot answer, the values of the
// last good read stay; before the first good read there are none.
func (registry *Registry) WatchBackups(read func(context.Context) ([]query.BackupHeartbeat, error)) {
	if registry == nil || registry.prometheusRegistry == nil || read == nil {
		return
	}
	registry.prometheusRegistry.MustRegister(&backupCollector{read: read})
}

func (*backupCollector) Describe(descriptions chan<- *prometheus.Desc) {
	descriptions <- backupLastSuccess
	descriptions <- backupSize
}

func (collector *backupCollector) Collect(samples chan<- prometheus.Metric) {
	collector.mu.Lock()
	defer collector.mu.Unlock()
	if now := time.Now(); now.Sub(collector.readAt) >= backupReadEvery {
		ctx, cancel := context.WithTimeout(context.Background(), backupReadTimeout)
		heartbeats, err := collector.read(ctx)
		cancel()
		collector.readAt = now
		// After a failed read the last good values stay. Their age keeps growing, which is the right signal;
		// dropping them would restart the "for" clock of every backup alert on each hiccup of the database.
		if err == nil {
			collector.last = heartbeats
		}
	}
	for _, heartbeat := range collector.last {
		samples <- prometheus.MustNewConstMetric(backupLastSuccess, prometheus.GaugeValue, float64(heartbeat.FinishedAt.Unix()), heartbeat.Store, heartbeat.Kind)
		samples <- prometheus.MustNewConstMetric(backupSize, prometheus.GaugeValue, float64(max(heartbeat.Bytes, 0)), heartbeat.Store, heartbeat.Kind)
	}
}
