package detection

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pglock"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// WithDetectionLease runs one detection pass on the replica that holds the
// detection lock and returns its count. Another replica holding the lock makes
// this a no-op that returns 0 and no error. The lock is a transaction lock, so
// it is released when run returns or the connection is lost.
func (store *DetectionStore) WithDetectionLease(ctx context.Context, run func(context.Context) (int, error)) (int, error) {
	var count int
	err := pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		queries := sqlcstore.New(tx)
		acquired, err := queries.TryTransactionLock(ctx, pglock.Detection)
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
