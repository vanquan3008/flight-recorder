package chtest

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry/telemetrytest"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// Config reaches the disposable ClickHouse named by the native host:port in
// TRACEPILOT_CLICKHOUSE_TEST_ADDRESS.
func Config(database string) config.ClickHouseConfig {
	return config.ClickHouseConfig{Addresses: []string{os.Getenv("TRACEPILOT_CLICKHOUSE_TEST_ADDRESS")},
		Database: database, Username: "default", DialTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		RequestTimeout: 10 * time.Second, MaxConnections: 4, ConnectionMaxLifetime: time.Hour, MigrationTimeout: 10 * time.Minute,
		Compression: config.ClickHouseCompressionLZ4}
}

// DropDatabase removes a disposable test database.
func DropDatabase(t testing.TB, configuration config.ClickHouseConfig) {
	t.Helper()
	connection, err := client.New(configuration, nil)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = connection.Close() }()
	if err := connection.OnServer(context.Background(), func(ctx context.Context, server *client.Client) error {
		return server.Exec(ctx, "DROP DATABASE IF EXISTS `"+configuration.Database+"`", nil)
	}); err != nil {
		t.Error("ClickHouse test cleanup failed", err)
	}
}

const (
	Project     = telemetrytest.Project
	Environment = telemetrytest.Environment
)

// Fixture is the joined store plus a raw client for statements the stores do not expose.
type Fixture struct {
	*clickhouse.Store
	Raw *client.Client
}

// New migrates a fresh database and drops it when the test ends.
func New(t testing.TB) *Fixture {
	t.Helper()
	if os.Getenv("TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=1 and TRACEPILOT_CLICKHOUSE_TEST_ADDRESS to a disposable ClickHouse")
	}
	configuration := Config(fmt.Sprintf("tracepilot_test_%d", time.Now().UnixNano()))
	store, err := clickhouse.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := client.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		DropDatabase(t, configuration)
		_ = raw.Close()
		store.Close()
	})
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &Fixture{Store: store, Raw: raw}
}

// Exec runs a statement the stores do not expose.
func (store *Fixture) Exec(ctx context.Context, statement string) error {
	return store.Raw.Exec(ctx, statement, nil)
}

// Count evaluates a query that returns one number.
func (store *Fixture) Count(t testing.TB, query string) int64 {
	t.Helper()
	type result struct {
		N int64 `ch:"n"`
	}
	rows, err := client.QueryRows[result](context.Background(), store.Raw, "SELECT toInt64(ifNull(("+query+"), 0)) AS n", nil)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	return rows[0].N
}

// WaitForMutations waits until every mutation in the test database has finished. Retention submits
// its deletes in the background, so a test reads the result only after they have run.
func (store *Fixture) WaitForMutations(t testing.TB) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for store.Count(t, "SELECT count() FROM system.mutations WHERE database = currentDatabase() AND NOT is_done") > 0 {
		if time.Now().After(deadline) {
			t.Fatal("ClickHouse mutations did not finish within 30 s")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
