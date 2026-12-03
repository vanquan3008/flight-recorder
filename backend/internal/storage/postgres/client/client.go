// Package client configures the PostgreSQL pool, session limits and query tracing.
package client

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vanquan3008/tracepilot/internal/config"
)

func Open(ctx context.Context, configuration config.DatabaseConfig, observer Observer) (*pgxpool.Pool, error) {
	poolConfiguration, err := parsePoolConfig(configuration)
	if err != nil {
		return nil, fmt.Errorf("parse database configuration: %w", err)
	}
	if observer != nil {
		poolConfiguration.ConnConfig.Tracer = queryTracer{observer: observer}
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfiguration)
	if err != nil {
		return nil, fmt.Errorf("open database pool: %w", err)
	}
	return pool, nil
}
