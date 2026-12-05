package client

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// Insert sends rows via async_insert and waits for flush confirmation (never retries; wraps ErrInsertUnconfirmed).
func Insert[Row any](ctx context.Context, client *Client, table string, rows []Row) (err error) {
	if len(rows) == 0 {
		return nil
	}
	ctx, cancel := client.bounded(ctx)
	defer cancel()
	started := time.Now()
	defer func() { client.observe(OperationInsert, started, len(rows), err != nil) }()

	batch, err := client.connection.PrepareBatch(clickhouse.Context(ctx, clickhouse.WithAsync(true)), "INSERT INTO "+table)
	if err != nil {
		return safeError(ctx, err, "prepare ClickHouse insert")
	}
	// Close does nothing after Send or Abort.
	defer func() { _ = batch.Close() }()
	for index := range rows {
		if appendError := batch.AppendStruct(&rows[index]); appendError != nil {
			_ = batch.Abort()
			return errors.New("encode ClickHouse row")
		}
	}
	if sendError := batch.Send(); sendError != nil {
		return fmt.Errorf("%w: %w", ErrInsertUnconfirmed, safeError(ctx, sendError, "send ClickHouse insert"))
	}
	return nil
}
