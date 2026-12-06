package maintenance

import (
	"context"
	"fmt"
	"time"

	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

func (store *MaintenanceStore) DeleteIncidentsBefore(ctx context.Context, before time.Time, batchSize int) (int64, error) {
	limit, err := batchLimit(batchSize)
	if err != nil {
		return 0, err
	}
	return deleteInSteps(ctx, batchSize,
		deleteStep{name: "incident occurrences", run: func(ctx context.Context) (int64, error) {
			return store.queries.DeleteExpiredIncidentOccurrences(ctx, sqlcstore.DeleteExpiredIncidentOccurrencesParams{Before: before, BatchSize: limit})
		}},
		deleteStep{name: "incident evidence", run: func(ctx context.Context) (int64, error) {
			return store.queries.DeleteExpiredIncidentEvidence(ctx, sqlcstore.DeleteExpiredIncidentEvidenceParams{Before: before, BatchSize: limit})
		}},
		// With their large histories gone, the cascade from here is status changes and replays.
		deleteStep{name: "incidents", run: func(ctx context.Context) (int64, error) {
			return store.queries.DeleteExpiredIncidents(ctx, sqlcstore.DeleteExpiredIncidentsParams{Before: before, BatchSize: limit})
		}},
		deleteStep{name: "issues", run: func(ctx context.Context) (int64, error) {
			return store.queries.DeleteExpiredIssues(ctx, sqlcstore.DeleteExpiredIssuesParams{Before: before, BatchSize: limit})
		}},
	)
}

// deleteStep removes at most one batch of one kind of row.
type deleteStep struct {
	name string
	run  func(context.Context) (int64, error)
}

func deleteInSteps(ctx context.Context, batchSize int, steps ...deleteStep) (int64, error) {
	var deleted int64
	for _, step := range steps {
		removed, err := step.run(ctx)
		deleted += removed
		if err != nil {
			return deleted, fmt.Errorf("delete expired %s: %w", step.name, err)
		}
		if removed >= int64(batchSize) {
			return deleted, nil
		}
	}
	return deleted, nil
}

func (store *MaintenanceStore) DeleteAuditBefore(ctx context.Context, before time.Time, batchSize int) (int64, error) {
	limit, err := batchLimit(batchSize)
	if err != nil {
		return 0, err
	}
	deleted, deleteError := store.queries.DeleteExpiredAuditEvents(ctx, sqlcstore.DeleteExpiredAuditEventsParams{Before: before, BatchSize: limit})
	if deleteError != nil {
		return 0, fmt.Errorf("delete expired audit events: %w", deleteError)
	}
	return deleted, nil
}

func (store *MaintenanceStore) DeleteDeliveriesBefore(ctx context.Context, before time.Time, batchSize int) (int64, error) {
	limit, err := batchLimit(batchSize)
	if err != nil {
		return 0, err
	}
	deleted, deleteError := store.queries.DeleteExpiredWebhookDeliveries(ctx, sqlcstore.DeleteExpiredWebhookDeliveriesParams{Before: before, BatchSize: limit})
	if deleteError != nil {
		return 0, fmt.Errorf("delete expired webhook deliveries: %w", deleteError)
	}
	return deleted, nil
}
