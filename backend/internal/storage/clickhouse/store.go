// Package clickhouse stores and reads telemetry in ClickHouse through the official Go driver. Each
// kind of data has its own package; Store joins them so callers see one storage.
package clickhouse

import (
	"context"
	"fmt"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/analytics"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/detection"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/logs"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/metrics"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/retention"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/rollups"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/schema"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/traces"
)

// Store reads and writes every kind of telemetry through one shared client. Its methods come from
// the embedded stores, and no two of them share a name.
type Store struct {
	client *client.Client
	*schema.Schema
	*logs.Logs
	*traces.Traces
	*metrics.Metrics
	*analytics.Analytics
	*detection.Detector
	*rollups.Rollups
	*retention.Retention
}

// New builds the store. observer, which may be nil, receives the outcome of every statement.
func New(cfg config.ClickHouseConfig, observer client.Observer) (*Store, error) {
	clickhouse, err := client.New(cfg, observer)
	if err != nil {
		return nil, err
	}
	return &Store{
		client:    clickhouse,
		Schema:    schema.New(clickhouse),
		Logs:      logs.New(clickhouse),
		Traces:    traces.New(clickhouse),
		Metrics:   metrics.New(clickhouse),
		Analytics: analytics.New(clickhouse),
		Detector:  detection.New(clickhouse),
		Rollups:   rollups.New(clickhouse),
		Retention: retention.New(clickhouse),
	}, nil
}

// Close closes the connection pool. Ingestion must have drained first. A failure to close
// changes nothing for a process that is shutting down, so it is not reported.
func (store *Store) Close() { _ = store.client.Close() }

// PoolStats reports the connections in use and idle, and the pool limit.
func (store *Store) PoolStats() (acquired, idle, limit int) { return store.client.PoolStats() }

// RunMigration opens a short-lived client and applies ("up") or reports ("status") the ClickHouse schema.
func RunMigration(ctx context.Context, cfg config.ClickHouseConfig, operation string) (string, error) {
	if operation != "up" && operation != "status" {
		return "", fmt.Errorf("unsupported ClickHouse migration operation %q", operation)
	}
	store, err := New(cfg, nil)
	if err != nil {
		return "", err
	}
	defer store.Close()
	if operation == "status" {
		state, err := store.MigrationStatus(ctx)
		return fmt.Sprintf("version: %d, target: %d, dirty: %t, pending: %v", state.Version, state.Target, state.Dirty, state.Pending), err
	}
	if err := store.Migrate(ctx); err != nil {
		return "", err
	}
	return "migrations applied", nil
}
