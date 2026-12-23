package schema_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func openWithPartition(t *testing.T, database string, partition config.LogPartition) *clickhouse.Store {
	t.Helper()
	configuration := chtest.Config(database)
	configuration.LogPartition = partition
	store, err := clickhouse.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(store.Close)
	return store
}

// Every granularity passes on its own table, and only there.
func TestReadinessRefusesAnotherLogPartitionIntegration(t *testing.T) {
	_ = chtest.New(t) // Skips the test unless a disposable ClickHouse is configured.
	ctx := context.Background()
	partitions := []config.LogPartition{config.LogPartitionDaily, config.LogPartitionWeekly, config.LogPartitionMonthly, config.LogPartitionYearly}
	for _, created := range partitions {
		database := fmt.Sprintf("tracepilot_test_%s_%d", created, time.Now().UnixNano())
		t.Cleanup(func() { chtest.DropDatabase(t, chtest.Config(database)) })
		if err := openWithPartition(t, database, created).Migrate(ctx); err != nil {
			t.Fatal(err)
		}
		for _, configured := range partitions {
			store := openWithPartition(t, database, configured)
			for name, check := range map[string]func(context.Context) error{"ready": store.Ready, "migrate": store.Migrate} {
				err := check(ctx)
				if configured == created && err != nil {
					t.Errorf("%s: %s table with its own setting: %v", name, created, err)
				}
				if configured != created && (err == nil || !strings.Contains(err.Error(), "LOG_PARTITION="+string(created))) {
					t.Errorf("%s: %s table opened as %s: %v", name, created, configured, err)
				}
			}
		}
	}
}
