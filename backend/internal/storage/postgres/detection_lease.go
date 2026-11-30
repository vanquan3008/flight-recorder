package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

const detectionLockKey = 7_203_411_007

// WithDetectionLease lets one replica refresh rollups and evaluate a pass.
// The transaction lock is released on completion or connection loss.
func (database *Database) WithDetectionLease(ctx context.Context, run func(context.Context) (int, error)) (int, error) {
	var count int
	err := pgx.BeginFunc(ctx, database.pool, func(tx pgx.Tx) error {
		queries := sqlcstore.New(tx)
		acquired, err := queries.TryTransactionLock(ctx, detectionLockKey)
		if err != nil || !acquired {
			return err
		}
		if err := queries.AllowIdleTransaction(ctx); err != nil {
			return err
		}
		count, err = run(ctx)
		return err
	})
	return count, err
}
