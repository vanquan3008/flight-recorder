package client_test

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// The request timeout bounds a server that accepts a connection and then says nothing.
func TestUnresponsiveServerTimesOut(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			accepted, err := listener.Accept()
			if err != nil {
				return
			}
			defer accepted.Close()
		}
	}()
	connection, err := client.New(config.ClickHouseConfig{Addresses: []string{listener.Addr().String()}, Database: "test", Username: "default",
		DialTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, RequestTimeout: 200 * time.Millisecond,
		MaxConnections: 1, ConnectionMaxLifetime: time.Hour, MigrationTimeout: 10 * time.Minute, Compression: config.ClickHouseCompressionLZ4}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	started := time.Now()
	if err := connection.Ping(context.Background()); !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > 5*time.Second {
		t.Fatalf("ping after %s: %v", time.Since(started), err)
	}
}
