package identity

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

func (store *IdentityStore) GetProjectRetention(ctx context.Context, projectID string) (*int32, error) {
	hours, err := store.queries.GetProjectRetention(ctx, projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrProjectNotFound
	}
	return hours, err
}

func (store *IdentityStore) UpdateProjectRetention(ctx context.Context, projectID string, hours *int32, actor auth.Actor) error {
	return store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		_, err := queries.UpdateProjectRetention(ctx, sqlcstore.UpdateProjectRetentionParams{ProjectID: projectID, RetentionHours: hours})
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.ErrProjectNotFound
		}
		if err != nil {
			return err
		}
		days, rest := telemetry.SplitRetention(hours)
		return recordAudit(ctx, queries, projectID, actor, "project.retention_updated", "project", projectID, map[string]any{"retention_days": days, "retention_hours": rest})
	})
}
