package retention

import (
	"context"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// StorageUsage reads part metadata; it does not scan retained telemetry.
func (store *Retention) StorageUsage(ctx context.Context) ([]query.StorageUsage, error) {
	parameters := map[string]string{"database": store.client.Config().Database}
	names := []string{}
	for _, table := range store.telemetryTables() {
		names = append(names, table.name)
	}
	return client.QueryRows[query.StorageUsage](ctx, store.client,
		"SELECT table, toUInt64(sum(rows)) AS rows, toUInt64(sum(bytes_on_disk)) AS bytes, toUInt64(count()) AS parts FROM system.parts WHERE database = {database:String} AND active AND "+client.InStrings("table", "table_", names, parameters)+" GROUP BY table", parameters)
}
