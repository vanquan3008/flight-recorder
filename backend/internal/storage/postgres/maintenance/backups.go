package maintenance

import (
	"context"
	"fmt"

	"github.com/vanquan3008/tracepilot/internal/query"
)

// BackupHeartbeats returns the last successful run of each kind of backup, as the backup job reported it.
func (store *MaintenanceStore) BackupHeartbeats(ctx context.Context) ([]query.BackupHeartbeat, error) {
	rows, err := store.queries.ListBackupHeartbeats(ctx)
	if err != nil {
		return nil, fmt.Errorf("list backup heartbeats: %w", err)
	}
	heartbeats := make([]query.BackupHeartbeat, len(rows))
	for index, row := range rows {
		heartbeats[index] = query.BackupHeartbeat{Store: row.Store, Kind: row.Kind, FinishedAt: row.FinishedAt, Bytes: row.SizeBytes}
	}
	return heartbeats, nil
}
