package metrics

import (
	"strings"
	"testing"
	"time"
)

func TestPostgresMetricsObserveOperationsAndReadiness(t *testing.T) {
	registry := New("test", "abc", "now")

	registry.SetDatabaseReady(true)
	registry.ObservePostgres("select", 15*time.Millisecond, false)
	registry.ObservePostgres("insert", 25*time.Millisecond, true)
	registry.ObservePostgres("unknown", -time.Millisecond, false)

	output := scrape(t, registry)
	for _, want := range []string{
		`tracepilot_database_ready 1`,
		`tracepilot_postgres_operations_total{operation="select",outcome="ok"} 1`,
		`tracepilot_postgres_operations_total{operation="insert",outcome="error"} 1`,
		`tracepilot_postgres_operations_total{operation="exec",outcome="ok"} 1`,
		`tracepilot_postgres_operation_duration_seconds_count{operation="select"} 1`,
		`tracepilot_postgres_operation_duration_seconds_count{operation="insert"} 1`,
		`tracepilot_postgres_operation_duration_seconds_count{operation="exec"} 1`,
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("metrics output missing %q:\n%s", want, output)
		}
	}

	registry.SetDatabaseReady(false)
	if !strings.Contains(scrape(t, registry), "tracepilot_database_ready 0") {
		t.Fatal("expected tracepilot_database_ready 0 after readiness cleared")
	}
}

func TestPoolSaturationIsReadAtScrapeTime(t *testing.T) {
	registry := New("test", "test", "test")
	reading := PoolSnapshot{Acquired: 3, Idle: 1, Max: 4, EmptyAcquires: 7, AcquireWait: 1500 * time.Millisecond}
	registry.WatchPool(func() PoolSnapshot { return reading })

	body := scrape(t, registry)
	for _, want := range []string{
		`tracepilot_db_pool_connections{state="acquired"} 3`,
		`tracepilot_db_pool_connections{state="max"} 4`,
		`tracepilot_db_pool_empty_acquires_total 7`,
		`tracepilot_db_pool_acquire_wait_seconds_total 1.5`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("scrape is missing %q:\n%s", want, body)
		}
	}
	reading.Acquired = 4
	if !strings.Contains(scrape(t, registry), `tracepilot_db_pool_connections{state="acquired"} 4`) {
		t.Fatal("a later scrape did not see the pool change")
	}
}
