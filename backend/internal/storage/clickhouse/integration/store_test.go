// Package integration runs the ClickHouse stores against a disposable ClickHouse server. Set
// TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=1 and TRACEPILOT_CLICKHOUSE_TEST_ADDRESS (native host:port)
// to run it.
package integration

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry/telemetrytest"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

const (
	testProject     = telemetrytest.Project
	testEnvironment = telemetrytest.Environment
)

// testStore is the joined store plus a raw client for statements the stores do not expose.
type testStore struct {
	*clickhouse.Store
	raw *client.Client
}

// integrationStore migrates a fresh database and drops it when the test ends.
func integrationStore(t testing.TB) *testStore {
	t.Helper()
	if os.Getenv("TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_CLICKHOUSE_INTEGRATION_TEST=1 and TRACEPILOT_CLICKHOUSE_TEST_ADDRESS to a disposable ClickHouse")
	}
	configuration := testConfig(fmt.Sprintf("tracepilot_test_%d", time.Now().UnixNano()))
	store, err := clickhouse.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := client.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		dropDatabase(t, configuration)
		_ = raw.Close()
		store.Close()
	})
	if err := store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return &testStore{Store: store, raw: raw}
}

// exec runs a statement the stores do not expose.
func (store *testStore) exec(ctx context.Context, statement string) error {
	return store.raw.Exec(ctx, statement, nil)
}

// count evaluates a query that returns one number.
func (store *testStore) count(t testing.TB, query string) int64 {
	t.Helper()
	type result struct {
		N int64 `ch:"n"`
	}
	rows, err := client.QueryRows[result](context.Background(), store.raw, "SELECT toInt64(ifNull(("+query+"), 0)) AS n", nil)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	return rows[0].N
}
