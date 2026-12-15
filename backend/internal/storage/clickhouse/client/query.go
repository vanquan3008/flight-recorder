package client

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// MaxResultBytes caps one result held in memory. The server enforces it on buffered queries and on
// the final result only, so large subqueries and joins are not limited by it.
const MaxResultBytes = 32 << 20

// Settings overrides ClickHouse settings for one statement.
type Settings = clickhouse.Settings

// arguments binds parameters on the server to the {name:Type} placeholders of a statement. Named
// values are escaped by the driver; they are never formatted into the statement.
func arguments(parameters map[string]string) []any {
	bound := make([]any, 0, len(parameters))
	for _, name := range slices.Sorted(maps.Keys(parameters)) {
		bound = append(bound, clickhouse.Named(name, parameters[name]))
	}
	return bound
}

func withSettings(ctx context.Context, settings Settings) context.Context {
	if len(settings) == 0 {
		return ctx
	}
	return clickhouse.Context(ctx, clickhouse.WithSettings(settings))
}

// Rows streams a result one row at a time. The caller must Close it.
type Rows struct {
	client    *Client
	rows      driver.Rows
	ctx       context.Context
	cancel    context.CancelFunc
	started   time.Time
	count     int
	failed    bool
	closeOnce sync.Once
}

// Query streams rows from ClickHouse; callers must bound memory and call Close.
func (client *Client) Query(ctx context.Context, statement string, parameters map[string]string, settings Settings) (*Rows, error) {
	return client.query(ctx, statement, parameters, client.readSettings(settings))
}

// QueryPage streams a cursor page whose consumer enforces a byte budget and
// cancels unread rows on Close. The full candidate set may exceed the buffered
// result limit before the consumer sees even the first block. Leave server
// profile limits intact and retain all scan, memory and concurrency budgets.
func (client *Client) QueryPage(ctx context.Context, statement string, parameters map[string]string, blockRows int) (*Rows, error) {
	settings := client.readSettings(Settings{"max_block_size": blockRows, "preferred_block_size_bytes": 1 << 20})
	delete(settings, "max_result_bytes")
	return client.query(ctx, statement, parameters, settings)
}

func (client *Client) query(ctx context.Context, statement string, parameters map[string]string, settings Settings) (*Rows, error) {
	// 1. Wait for a bounded read slot
	ctx, cancel := client.bounded(ctx)
	started := time.Now()
	select {
	case client.readSlots <- struct{}{}:
	case <-ctx.Done():
		if observer, ok := client.observer.(interface{ ObserveClickHouseReadWait(time.Duration) }); ok {
			observer.ObserveClickHouseReadWait(time.Since(started))
		}
		cancel()
		client.observe(OperationQuery, started, 0, true)
		return nil, ctx.Err()
	}
	if observer, ok := client.observer.(interface{ ObserveClickHouseReadWait(time.Duration) }); ok {
		observer.ObserveClickHouseReadWait(time.Since(started))
	}

	// 2. Execute query with bound parameters and optional settings
	rows, err := client.connection.Query(withSettings(ctx, settings), statement, arguments(parameters)...)
	if err != nil {
		<-client.readSlots
		err = safeError(ctx, err, "ClickHouse query failed")
		cancel()
		client.observe(OperationQuery, started, 0, true)
		return nil, err
	}
	return &Rows{client: client, rows: rows, ctx: ctx, cancel: cancel, started: started}, nil
}

func (rows *Rows) Next() bool {
	if !rows.rows.Next() {
		return false
	}
	rows.count++
	return true
}

// Scan reads the current row into row (`ch` struct tags; ClickHouse UInt64 requires uint64).
func (rows *Rows) Scan(row any) error {
	if err := rows.rows.ScanStruct(row); err != nil {
		rows.failed = true
		return safeError(rows.ctx, err, "decode ClickHouse rows")
	}
	return nil
}

// Err reports a failure that ended the result early. A partial result must not be used.
func (rows *Rows) Err() error {
	if err := rows.rows.Err(); err != nil {
		rows.failed = true
		return safeError(rows.ctx, err, "read ClickHouse response")
	}
	return nil
}

// Close releases the connection. It is safe to call before the result is exhausted.
func (rows *Rows) Close() {
	rows.closeOnce.Do(func() {
		rows.cancel()
		_ = rows.rows.Close()
		<-rows.client.readSlots
		rows.client.observe(OperationQuery, rows.started, rows.count, rows.failed)
	})
}

// QueryRows runs a query and returns every row, failing with ErrResultTooLarge when the result
// exceeds MaxResultBytes.
func QueryRows[T any](ctx context.Context, client *Client, statement string, parameters map[string]string) ([]T, error) {
	rows, err := client.Query(ctx, statement, parameters, Settings{"max_result_bytes": MaxResultBytes})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []T{}
	for rows.Next() {
		var row T
		if err := rows.Scan(&row); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// Exec runs a statement that returns no rows.
func (client *Client) Exec(ctx context.Context, statement string, parameters map[string]string) error {
	return client.exec(ctx, client.configuration.RequestTimeout, statement, parameters, nil)
}

// ExecWith runs a statement that returns no rows with settings of its own.
func (client *Client) ExecWith(ctx context.Context, statement string, parameters map[string]string, settings Settings) error {
	return client.exec(ctx, client.configuration.RequestTimeout, statement, parameters, settings)
}

// ExecSchema runs a schema migration statement under the migration timeout, on the
// client and on the server, since one may copy a whole table. See schemaSettings.
func (client *Client) ExecSchema(ctx context.Context, statement string) error {
	return client.exec(ctx, client.configuration.MigrationTimeout, statement, nil, schemaSettings(client.configuration))
}

func (client *Client) exec(ctx context.Context, timeout time.Duration, statement string, parameters map[string]string, settings Settings) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	err := client.connection.Exec(withSettings(ctx, settings), statement, arguments(parameters)...)
	client.observe(OperationExec, started, 0, err != nil)
	if err != nil {
		return safeError(ctx, err, "ClickHouse statement failed")
	}
	return nil
}
