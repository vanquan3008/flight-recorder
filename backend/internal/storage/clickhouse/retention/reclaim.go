package retention

import (
	"context"

	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// reclaimShare is the part of a partition's rows, one in reclaimShare, that must be deleted before it is
// rewritten. It bounds the disk that deleted rows hold, and keeps a partition from being rewritten for
// every small delete.
const reclaimShare = 5

const maskedPartitionsSQL = `SELECT partition_id AS id, toInt64(sum(rows)) AS rows FROM system.parts
WHERE database = {database:String} AND table = {table:String} AND active
GROUP BY partition_id
HAVING max(has_lightweight_delete) = 1`

const unfinishedMutationSQL = `SELECT 1 FROM system.mutations
WHERE database = {database:String} AND table = {table:String} AND NOT is_done
LIMIT 1`

type partitionRows struct {
	ID   string `ch:"id"`
	Rows int64  `ch:"rows"`
}

// ReclaimDeletedRows frees the disk of rows that ExpireProjectTelemetry deleted from partitions that
// other projects still need. A lightweight DELETE only hides rows until a merge rewrites their part, and
// ClickHouse may never merge a large old part again. Each call rewrites, in the background, at most one
// partition of every table: the one with the most deleted rows, once they are a fifth of it.
func (store *Retention) ReclaimDeletedRows(ctx context.Context) error {
	for _, table := range store.telemetryTables() {
		scope := map[string]string{"database": store.client.Config().Database, "table": table.name}
		busy, err := store.exists(ctx, unfinishedMutationSQL, scope)
		if err != nil {
			return err
		}
		if busy {
			continue
		}
		partition, err := store.mostDeletedPartition(ctx, table.name, scope)
		if err != nil {
			return err
		}
		if partition == "" {
			continue
		}
		if err := store.client.ExecWith(ctx, "ALTER TABLE "+table.name+" APPLY DELETED MASK IN PARTITION ID '"+partition+"'", nil,
			client.Settings{"mutations_sync": 0}); err != nil {
			return err
		}
	}
	return nil
}

func (store *Retention) mostDeletedPartition(ctx context.Context, table string, scope map[string]string) (string, error) {
	masked, err := client.QueryRows[partitionRows](ctx, store.client, maskedPartitionsSQL, scope)
	if err != nil || len(masked) == 0 {
		return "", err
	}
	total, ids, parameters := map[string]int64{}, make([]string, 0, len(masked)), map[string]string{}
	for _, partition := range masked {
		if !digits(partition.ID) {
			continue // Every telemetry partition ID is a date, which is safe to place in a statement.
		}
		total[partition.ID] = partition.Rows
		ids = append(ids, partition.ID)
	}
	if len(ids) == 0 {
		return "", nil
	}
	// Reads only the delete mask, and sees the rows it hides.
	deleted, err := client.QueryRows[partitionRows](ctx, store.client, "SELECT _partition_id AS id, toInt64(countIf(_row_exists = 0)) AS rows FROM "+table+
		" WHERE "+client.InStrings("_partition_id", "partition_", ids, parameters)+" GROUP BY id SETTINGS apply_deleted_mask = 0", parameters)
	if err != nil {
		return "", err
	}
	var most partitionRows
	for _, partition := range deleted {
		if partition.Rows > most.Rows && partition.Rows*reclaimShare >= total[partition.ID] {
			most = partition
		}
	}
	return most.ID, nil
}
