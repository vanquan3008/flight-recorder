// Package detection coordinates PostgreSQL leases for background detection passes.
package detection

import "github.com/jackc/pgx/v5/pgxpool"

type DetectionStore struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *DetectionStore {
	return &DetectionStore{pool: pool}
}
