// Package schema validates the PostgreSQL schema used by the runtime pool.
package schema

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vanquan3008/tracepilot/internal/storage/postgres/migrations"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

type SchemaStore struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *SchemaStore { return &SchemaStore{pool: pool} }

func (store *SchemaStore) Ready(readinessContext context.Context) error {
	state, queryError := sqlcstore.New(store.pool).GetSchemaVersion(readinessContext)
	if queryError != nil {
		var pgError *pgconn.PgError
		if errors.Is(queryError, pgx.ErrNoRows) || (errors.As(queryError, &pgError) && pgError.Code == "42P01") {
			return fmt.Errorf("database schema is not initialized; run tracepilot migrate up: %w", queryError)
		}
		return fmt.Errorf("read schema version: %w", queryError)
	}
	expected, err := migrations.CurrentVersion()
	if err != nil {
		return fmt.Errorf("read embedded migration version: %w", err)
	}
	if state.Dirty || uint(state.Version) != expected {
		return fmt.Errorf("schema version is %d (dirty=%t), expected %d; repair the schema or run tracepilot migrate up", state.Version, state.Dirty, expected)
	}
	return nil
}
