// Package pgtest shares fixtures for PostgreSQL feature integration tests.
package pgtest

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/client"
)

// Database exposes its pool only to integration tests for fixtures and assertions.
type Database struct {
	*postgres.Database
	Pool *pgxpool.Pool
}

type Options = postgres.Options

func Open(ctx context.Context, cfg config.DatabaseConfig) (*Database, error) {
	return OpenWithOptions(ctx, cfg, Options{})
}

func OpenWithOptions(ctx context.Context, cfg config.DatabaseConfig, options Options) (*Database, error) {
	pool, err := client.Open(ctx, cfg, options.Observer)
	if err != nil {
		return nil, err
	}
	database, err := postgres.New(pool, options.WebhookEncryptionKey)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Database{Database: database, Pool: pool}, nil
}
