package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry/telemetrytest"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// testConfig reaches the disposable ClickHouse named by the native host:port in
// TRACEPILOT_CLICKHOUSE_TEST_ADDRESS.
func testConfig(database string) config.ClickHouseConfig {
	return config.ClickHouseConfig{Addresses: []string{os.Getenv("TRACEPILOT_CLICKHOUSE_TEST_ADDRESS")},
		Database: database, Username: "default", DialTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		RequestTimeout: 10 * time.Second, MaxConnections: 4, ConnectionMaxLifetime: time.Hour, MigrationTimeout: 10 * time.Minute,
		Compression: config.ClickHouseCompressionLZ4}
}

// dropDatabase removes a disposable test database.
func dropDatabase(t testing.TB, configuration config.ClickHouseConfig) {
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

// testSpan is a failed database span of 1.5 ms in the test project.
func testSpan(at time.Time, identity string) telemetry.Event {
	return telemetry.Event{ID: telemetry.DeterministicID(at, identity), ProjectID: telemetrytest.Project, EnvironmentID: telemetrytest.Environment,
		ServiceName: "api", Signal: telemetry.SignalTrace, Type: telemetry.EventHTTPClient, Timestamp: at, Duration: 1500 * time.Microsecond,
		TraceID: "0123456789abcdef0123456789abcdef", SpanID: "0123456789abcdef", Operation: "SELECT orders", SpanKind: 3, Status: "ERROR",
		RecordAttributes: map[string]any{"db.system": "postgresql", "db.namespace": "orders"},
		SpanEvents:       []telemetry.SpanEvent{{Timestamp: at, Name: "exception", Attributes: map[string]any{"exception.type": "Timeout"}}},
	}
}

// testLog is an INFO log record in the test project.
func testLog(at time.Time, identity string) telemetry.Event {
	return telemetry.Event{ID: telemetry.DeterministicID(at, identity), ProjectID: telemetrytest.Project, EnvironmentID: telemetrytest.Environment,
		ServiceName: "api", Signal: telemetry.SignalLog, Type: telemetry.EventLog, Timestamp: at, SeverityNumber: 9,
		LogBody: map[string]any{"message": "đặt hàng\t\"ok\""}, RecordAttributes: map[string]any{"request.id": "r1"}}
}
