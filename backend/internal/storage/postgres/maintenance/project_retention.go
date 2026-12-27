package maintenance

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pglock"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// Telemetry lives in ClickHouse, but its retention policies live with the projects in
// PostgreSQL. ClickHouse cleanup runs inside these helpers so a policy cannot change between
// choosing a cutoff and removing the rows it governs.

// WithLongestRetention runs work with the cutoff every project's policy has
// passed, holding the policy catalog lock until work returns. It skips work when
// any project keeps telemetry indefinitely.
func (store *MaintenanceStore) WithLongestRetention(ctx context.Context, now time.Time, fallback time.Duration, work func(time.Time) error) error {
	return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		queries := store.queries.WithTx(tx)
		if err := queries.AcquireTransactionLock(ctx, pglock.ClickHousePartitions); err != nil {
			return err
		}
		if err := queries.AllowIdleTransaction(ctx); err != nil {
			return err
		}
		if err := queries.LockProjectRetentionCatalog(ctx); err != nil {
			return err
		}
		projects, err := queries.ListProjectRetention(ctx)
		if err != nil {
			return err
		}
		if longest := longestRetention(projects, fallback); longest > 0 {
			return work(now.Add(-longest))
		}
		return nil
	})
}

// longestRetention returns 0 when any project keeps telemetry indefinitely.
func longestRetention(projects []sqlcstore.ListProjectRetentionRow, fallback time.Duration) time.Duration {
	var longest time.Duration
	for _, project := range projects {
		age := telemetry.RetentionAge(project.TelemetryRetentionHours, fallback)
		if age == 0 {
			return 0
		}
		longest = max(longest, age)
	}
	return longest
}

func (store *MaintenanceStore) ListRetentionProjects(ctx context.Context) ([]string, error) {
	projects, err := store.queries.ListProjectRetention(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(projects))
	for _, project := range projects {
		ids = append(ids, project.ID)
	}
	return ids, nil
}

// WithProjectRetention runs work with the project's cleanup cutoff and releases the policy lock only
// after work returns, so a policy update and a worker cannot select different cutoffs. It
// skips work for a missing project and for one that keeps telemetry indefinitely.
func (store *MaintenanceStore) WithProjectRetention(ctx context.Context, projectID string, now time.Time, fallback time.Duration, work func(time.Time) error) error {
	return pgx.BeginFunc(ctx, store.pool, func(tx pgx.Tx) error {
		queries := store.queries.WithTx(tx)
		if err := queries.AllowIdleTransaction(ctx); err != nil {
			return err
		}
		hours, err := queries.LockProjectRetention(ctx, projectID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		age := telemetry.RetentionAge(hours, fallback)
		if age == 0 {
			return nil
		}
		return work(telemetry.CleanupCutoff(now, age))
	})
}
