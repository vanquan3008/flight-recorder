package main

import (
	"context"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// testClickHouse reaches the disposable ClickHouse named by the native host:port in
// TRACEPILOT_CLICKHOUSE_TEST_ADDRESS.
func testClickHouse(database string) config.ClickHouseConfig {
	return config.ClickHouseConfig{Addresses: []string{os.Getenv("TRACEPILOT_CLICKHOUSE_TEST_ADDRESS")},
		Database: database, Username: "default", DialTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		RequestTimeout: 10 * time.Second, MaxConnections: 4, ConnectionMaxLifetime: time.Hour, MigrationTimeout: 10 * time.Minute,
		Compression: config.ClickHouseCompressionLZ4}
}

// dropClickHouseDatabase removes a disposable test database.
func dropClickHouseDatabase(t testing.TB, configuration config.ClickHouseConfig) {
	t.Helper()
	connection, err := client.New(configuration, nil)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() { _ = connection.Close() }()
	if err := connection.OnServer(context.Background(), func(ctx context.Context, server *client.Client) error {
		return server.Exec(ctx, "DROP DATABASE IF EXISTS `"+configuration.Database+"`", nil)
	}); err != nil {
		t.Error("ClickHouse test cleanup failed", err)
	}
}

// unavailableClickHouse listens like a ClickHouse that drops every connection, and counts the attempts.
func unavailableClickHouse(t *testing.T) (config.ClickHouseConfig, *atomic.Int32) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	attempts := &atomic.Int32{}
	go func() {
		for {
			accepted, err := listener.Accept()
			if err != nil {
				return
			}
			attempts.Add(1)
			_ = accepted.Close()
		}
	}()
	configuration := testClickHouse("test")
	configuration.Addresses, configuration.RequestTimeout = []string{listener.Addr().String()}, time.Second
	return configuration, attempts
}
