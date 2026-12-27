package metrics

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/vanquan3008/tracepilot/internal/query"
)

func TestBackupFreshnessIsExposedAndOutlastsAFailedRead(t *testing.T) {
	registry := New("test", "test", "test")
	var reads int
	registry.WatchBackups(func(context.Context) ([]query.BackupHeartbeat, error) {
		reads++
		return []query.BackupHeartbeat{{Store: "postgres", Kind: "wal", FinishedAt: time.Unix(1_800_000_000, 0), Bytes: -5}}, nil
	})
	scrape := func() string {
		response := httptest.NewRecorder()
		registry.Handler().ServeHTTP(response, httptest.NewRequest("GET", "/metrics", nil))
		return response.Body.String()
	}
	first, second := scrape(), scrape()
	const sample = `tracepilot_backup_last_success_timestamp_seconds{kind="wal",store="postgres"} 1.8e+09`
	if !strings.Contains(first, sample) || !strings.Contains(second, `tracepilot_backup_size_bytes{kind="wal",store="postgres"} 0`) || reads != 1 {
		t.Fatalf("%d reads for two scrapes; first scrape:\n%s", reads, first)
	}

	// A database that stops answering must not make the backup look as if it never ran: that would restart
	// the waiting time of every backup alert. The last good time stays, and keeps ageing.
	failing := false
	collector := &backupCollector{read: func(context.Context) ([]query.BackupHeartbeat, error) {
		if failing {
			return nil, errors.New("database is down")
		}
		return []query.BackupHeartbeat{{Store: "clickhouse", Kind: "full", FinishedAt: time.Unix(1_800_000_000, 0)}}, nil
	}}
	samples := func() int {
		collector.readAt = time.Time{} // the next scrape reads again
		output := make(chan prometheus.Metric, 8)
		collector.Collect(output)
		return len(output)
	}
	if before := samples(); before != 2 {
		t.Fatalf("%d samples after a good read, want 2", before)
	}
	failing = true
	if after := samples(); after != 2 {
		t.Fatalf("%d samples after a failed read, want the 2 of the last good one", after)
	}
	empty := &backupCollector{read: func(context.Context) ([]query.BackupHeartbeat, error) { return nil, errors.New("database is down") }}
	output := make(chan prometheus.Metric, 8)
	if empty.Collect(output); len(output) != 0 {
		t.Fatal("a collector that never read anything exposed a backup time")
	}
}
