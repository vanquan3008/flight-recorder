// Package maintenance removes expired PostgreSQL history (incidents, audit entries and webhook
// deliveries) and holds the project retention policies while ClickHouse expires telemetry.
package maintenance

import (
	"github.com/jackc/pgx/v5/pgxpool"

	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

type MaintenanceStore struct {
	pool    *pgxpool.Pool
	queries *sqlcstore.Queries
}

func New(pool *pgxpool.Pool) *MaintenanceStore {
	return &MaintenanceStore{pool: pool, queries: sqlcstore.New(pool)}
}
