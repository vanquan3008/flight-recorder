package client

import (
	"context"
	"errors"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"

	"github.com/vanquan3008/tracepilot/internal/config"
)

const serverDatabase = "default"

// Supported ClickHouse operation kinds.
const (
	OperationQuery  = "query"
	OperationExec   = "exec"
	OperationInsert = "insert"
)

// Observer records ClickHouse operation metrics.
// Implementations must be safe for concurrent use.
type Observer interface {
	ObserveClickHouse(
		operation string,
		duration time.Duration,
		rows int,
		failed bool,
	)
}

// Client manages a long-lived ClickHouse connection pool.
// It is safe for concurrent use after initialization.
type Client struct {
	connection    driver.Conn
	configuration config.ClickHouseConfig
	observer      Observer
	readSlots     chan struct{}
}

// New validates the configuration and initializes a connection pool.
// Connections are established lazily on first use.
func New(
	configuration config.ClickHouseConfig,
	observer Observer,
) (*Client, error) {
	if err := configuration.Validate(); err != nil {
		return nil, err
	}

	return connect(
		configuration,
		configuration.Database,
		observer,
	)
}

// connect initializes a connection pool for the specified database.
func connect(
	configuration config.ClickHouseConfig,
	database string,
	observer Observer,
) (*Client, error) {
	options, err := driverOptions(configuration, database)
	if err != nil {
		return nil, err
	}

	connection, err := clickhouse.Open(options)
	if err != nil {
		// Avoid exposing sensitive connection information.
		return nil, errors.New("initialize ClickHouse connection pool")
	}

	return &Client{
		connection:    connection,
		configuration: configuration,
		observer:      observer,
		readSlots:     make(chan struct{}, max(1, configuration.MaxConnections/4)),
	}, nil
}

// Config returns the configuration used to initialize the client.
func (client *Client) Config() config.ClickHouseConfig {
	return client.configuration
}

// Close releases the connection pool.
// Callers must stop database operations before closing the client.
func (client *Client) Close() error {
	if err := client.connection.Close(); err != nil {
		return errors.New("close ClickHouse connection pool")
	}

	return nil
}

// Ping verifies connectivity and authentication.
func (client *Client) Ping(ctx context.Context) error {
	requestContext, cancel := client.bounded(ctx)
	defer cancel()

	if err := client.connection.Ping(requestContext); err != nil {
		return safeError(
			requestContext,
			err,
			"ClickHouse ping failed",
		)
	}

	return nil
}

// PoolStats returns the current connection pool statistics.
func (client *Client) PoolStats() (
	acquired int,
	idle int,
	limit int,
) {
	statistics := client.connection.Stats()

	return statistics.Open,
		statistics.Idle,
		statistics.MaxOpenConns
}

// OnServer executes administrative operations using a temporary
// connection pool connected to the default database.
func (client *Client) OnServer(
	ctx context.Context,
	work func(context.Context, *Client) error,
) (operationError error) {
	if work == nil {
		return errors.New("administrative operation is required")
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	serverContext, cancel := client.bounded(ctx)
	defer cancel()

	serverConfiguration := client.configuration
	serverConfiguration.Database = serverDatabase

	serverClient, err := connect(
		serverConfiguration,
		serverDatabase,
		client.observer,
	)
	if err != nil {
		return err
	}

	defer func() {
		operationError = errors.Join(
			operationError,
			serverClient.Close(),
		)
	}()

	return work(serverContext, serverClient)
}

// bounded applies the configured client-side request timeout.
func (client *Client) bounded(
	ctx context.Context,
) (context.Context, context.CancelFunc) {
	return context.WithTimeout(
		ctx,
		client.configuration.RequestTimeout,
	)
}

// observe records the outcome of a ClickHouse operation.
func (client *Client) observe(
	operation string,
	startedAt time.Time,
	rows int,
	failed bool,
) {
	if client.observer == nil {
		return
	}

	client.observer.ObserveClickHouse(
		operation,
		time.Since(startedAt),
		rows,
		failed,
	)
}
