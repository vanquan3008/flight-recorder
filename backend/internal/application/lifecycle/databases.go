// Package lifecycle coordinates availability and shutdown of the databases.
package lifecycle

import (
	"context"
	"fmt"

	"golang.org/x/sync/errgroup"
)

type database interface {
	Ready(context.Context) error
	Close()
}

type Databases struct {
	postgres   database
	clickhouse database
}

func NewDatabases(postgres, clickhouse database) *Databases {
	return &Databases{
		postgres:   postgres,
		clickhouse: clickhouse,
	}
}

func (databases *Databases) Ready(ctx context.Context) error {
	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		if err := databases.postgres.Ready(ctx); err != nil {
			return fmt.Errorf("PostgreSQL readiness: %w", err)
		}
		return nil
	})
	group.Go(func() error {
		if err := databases.clickhouse.Ready(ctx); err != nil {
			return fmt.Errorf("ClickHouse readiness: %w", err)
		}
		return nil
	})
	return group.Wait()
}

func (databases *Databases) Close() {
	databases.clickhouse.Close()
	databases.postgres.Close()
}
