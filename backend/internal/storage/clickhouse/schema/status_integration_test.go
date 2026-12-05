package schema_test

import (
	"context"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/schema"
)

func TestStatusOfAMissingDatabaseDoesNotCreateItIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	configuration := store.Raw.Config()
	configuration.Database += "_absent"
	connection, err := client.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	state, err := schema.New(connection).MigrationStatus(ctx)
	if err != nil || state.Version != 0 || len(state.Pending) == 0 {
		t.Fatalf("status = %+v, %v", state, err)
	}
	if created := store.Count(t, "SELECT count() FROM system.databases WHERE name = '"+configuration.Database+"'"); created != 0 {
		t.Fatal("reading status created the database")
	}
}
