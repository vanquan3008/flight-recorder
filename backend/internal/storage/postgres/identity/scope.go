package identity

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pglock"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

func (store *IdentityStore) EnsureIngestionScope(ctx context.Context, ingestion config.IngestionConfig) error {
	if executeError := pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		queries := sqlcstore.New(transaction)
		if lockError := queries.AcquireTransactionLock(ctx, pglock.ScopeProvisioning); lockError != nil {
			return lockError
		}
		return queries.EnsureIngestionScope(ctx, sqlcstore.EnsureIngestionScopeParams{
			ProjectID: ingestion.ProjectID, ProjectSlug: ingestion.ProjectSlug, ProjectName: ingestion.ProjectName,
			EnvironmentID: ingestion.EnvironmentID, EnvironmentName: ingestion.EnvironmentName,
		})
	}); executeError != nil {
		return fmt.Errorf("ensure ingestion scope: %w", executeError)
	}
	return nil
}
