package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/query"
)

func TestClickHouseOperationsAndPoolAreExposed(t *testing.T) {
	registry := New("test", "test", "test")
	registry.ObserveClickHouse("insert", time.Millisecond, 3, false)
	registry.ObserveClickHouse("insert", time.Millisecond, 5, true)
	registry.ObserveClickHouse("query", time.Millisecond, 7, false)
	registry.WatchClickHousePool(func() (int, int, int) { return 3, 2, 8 })
	registry.ObserveClickHouseStorage([]query.StorageUsage{{Table: "tracepilot_log_records", Rows: 42, Bytes: 1024, Parts: 2}})
	registry.ObserveClickHouseReadWait(time.Millisecond)
	registry.ObserveLiveDropped(2)
	response := httptest.NewRecorder()
	registry.Handler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	body := response.Body.String()
	for _, line := range []string{
		`tracepilot_clickhouse_operations_total{operation="insert",outcome="error"} 1`,
		`tracepilot_clickhouse_operations_total{operation="query",outcome="ok"} 1`,
		"tracepilot_clickhouse_inserted_records_total 3",
		`tracepilot_clickhouse_pool_connections{state="max"} 8`,
		`tracepilot_clickhouse_storage_bytes{table="tracepilot_log_records"} 1024`,
		`tracepilot_clickhouse_storage_rows{table="tracepilot_log_records"} 42`,
		`tracepilot_clickhouse_storage_parts{table="tracepilot_log_records"} 2`,
		`tracepilot_clickhouse_read_wait_seconds_count 1`,
		`tracepilot_live_dropped_events_total 2`,
	} {
		if !strings.Contains(body, line) {
			t.Errorf("missing %q", line)
		}
	}
}
