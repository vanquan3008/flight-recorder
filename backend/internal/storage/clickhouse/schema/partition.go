package schema

import (
	"context"
	"errors"
	"fmt"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

type tablePartition struct {
	Key string `ch:"partition_key"`
}

// checkLogPartition refuses a log table whose partitions differ from the configured ones. Retention
// reads how much time a partition covers from the configuration, so with a daily setting it would drop
// a weekly partition while most of its logs are still within the policy.
func (store *Schema) checkLogPartition(ctx context.Context) error {
	tables, err := client.QueryRows[tablePartition](ctx, store.client, `SELECT partition_key FROM system.tables
WHERE database = {database:String} AND name = 'tracepilot_log_records'`,
		map[string]string{"database": store.client.Config().Database})
	if err != nil {
		return err
	}
	if len(tables) != 1 {
		return errors.New("ClickHouse schema requires tracepilot_log_records; check its definition and runtime grants")
	}
	return matchLogPartition(tables[0].Key, store.client.Config().LogPartition)
}

func matchLogPartition(key string, configured config.LogPartition) error {
	if key == configured.PartitionExpr() {
		return nil
	}
	for _, actual := range []config.LogPartition{config.LogPartitionDaily, config.LogPartitionWeekly, config.LogPartitionMonthly, config.LogPartitionYearly} {
		if key == actual.PartitionExpr() {
			return fmt.Errorf("tracepilot_log_records was created with %s partitions; set TRACEPILOT_CLICKHOUSE_LOG_PARTITION=%s, or move the logs to a new table before changing it", actual, actual)
		}
	}
	return fmt.Errorf("tracepilot_log_records has an unsupported partition key %q", key)
}
