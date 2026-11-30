package integration

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/schema"
)

// Parameters are bound on the server, so what a user types must read back and match unchanged.
func TestParametersRoundTripSpecialCharactersIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	for _, value := range []string{"plain", `quo'te "double"`, `back\slash\n`, "tab\tand\nline\r", "nul\x00byte",
		"đặt hàng ✓", "100% _ {name:String} ? @p $1", "') OR 1=1 --", `\N`, "NULL"} {
		type echo struct {
			Value string `ch:"value"`
			Match uint8  `ch:"matches"`
		}
		rows, err := client.QueryRows[echo](ctx, store.raw, "SELECT {text:String} AS value, {text:String} = unhex({hex:String}) AS matches",
			map[string]string{"text": value, "hex": fmt.Sprintf("%x", value)})
		if err != nil || len(rows) != 1 || rows[0].Value != value || rows[0].Match != 1 {
			t.Errorf("parameter %q read back as %+v, %v", value, rows, err)
		}
	}
	at := time.Now().UTC().Truncate(time.Millisecond)
	log := testLog(at, "special")
	log.ServiceName = "api\t'\\ {x:String}"
	if err := store.StoreLogs(ctx, testProject, testEnvironment, []telemetry.Event{log}); err != nil {
		t.Fatal(err)
	}
	found, _, err := store.ListLogs(ctx, testProject, query.LogFilter{EnvironmentID: testEnvironment, Service: log.ServiceName, Limit: 10})
	if err != nil || len(found) != 1 || found[0].ServiceName != log.ServiceName {
		t.Fatalf("filter by special characters = %+v, %v", found, err)
	}
}

// A server may default to either insert mode, so the check uses an account that defaults to
// unbuffered, unacknowledged inserts: only the client's own settings can change that.
func TestInsertsUseAcknowledgedAsyncInsertsIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	configuration := store.raw.Config()
	user := configuration.Database + "_writer"
	if err := store.exec(ctx, "CREATE USER "+user+" IDENTIFIED WITH no_password SETTINGS async_insert = 0, wait_for_async_insert = 0"); err != nil {
		t.Skip("requires an account that may create users:", err)
	}
	t.Cleanup(func() {
		if err := store.exec(context.Background(), "DROP USER "+user); err != nil {
			t.Error(err)
		}
	})
	if err := store.exec(ctx, "GRANT SELECT, INSERT ON "+configuration.Database+".* TO "+user); err != nil {
		t.Fatal(err)
	}
	configuration.Username = user
	writer, err := clickhouse.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err := writer.StoreSpans(ctx, testProject, testEnvironment, []telemetry.Event{testSpan(time.Now().UTC(), "async")}); err != nil {
		t.Fatal(err)
	}
	// The row is readable as soon as the insert returns.
	if stored := store.count(t, "SELECT count() FROM tracepilot_spans"); stored != 1 {
		t.Fatalf("acknowledged rows = %d", stored)
	}
	if err := store.exec(ctx, "SYSTEM FLUSH LOGS"); err != nil {
		t.Fatal(err)
	}
	logged := store.count(t, "SELECT count() FROM system.query_log WHERE type = 'QueryFinish' AND user = '"+user+"' "+
		"AND query LIKE 'INSERT INTO tracepilot_spans%' AND Settings['async_insert'] = '1' AND Settings['wait_for_async_insert'] = '1'")
	if logged != 1 {
		t.Fatalf("acknowledged async span inserts = %d", logged)
	}
}

func TestOversizedResultIsRejectedIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	type wide struct {
		Value string `ch:"value"`
	}
	rows, err := client.QueryRows[wide](ctx, store.raw, "SELECT repeat(toString(number % 10), 1000000) AS value FROM numbers(64)", nil)
	if !errors.Is(err, client.ErrResultTooLarge) || rows != nil {
		t.Fatalf("a 64 MiB result returned %d rows, %v", len(rows), err)
	}
	// The limit is on the result, not on what a subquery reads.
	type counted struct {
		N uint64 `ch:"n"`
	}
	large, err := client.QueryRows[counted](ctx, store.raw, "SELECT count() AS n FROM (SELECT repeat('x', 1000000) FROM numbers(64))", nil)
	if err != nil || len(large) != 1 || large[0].N != 64 {
		t.Fatalf("a large subquery was limited: %+v, %v", large, err)
	}
}

func TestReadGateLeavesConnectionsForWritesAndReleasesOnCloseIntegration(t *testing.T) {
	store := integrationStore(t)
	ctx := context.Background()
	rows, err := store.raw.Query(ctx, "SELECT 1", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	blocked, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if _, err := store.raw.Query(blocked, "SELECT 1", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("read gate: %v", err)
	}
	if err := store.raw.Exec(ctx, "INSERT INTO tracepilot_schema_migrations VALUES (0, false)", nil); err != nil {
		t.Fatal("read blocked a write:", err)
	}
	rows.Close()
	rows.Close()
	next, err := store.raw.Query(ctx, "SELECT 1", nil, nil)
	if err != nil {
		t.Fatal("closed rows did not release the read slot:", err)
	}
	next.Close()
}

func TestClosingAnEarlyPageCancelsTheUnreadResultIntegration(t *testing.T) {
	store := integrationStore(t)
	rows, err := store.raw.Query(context.Background(), "SELECT number, sleepEachRow(0.05) AS pause FROM numbers(60) SETTINGS max_block_size=1", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !rows.Next() {
		t.Fatal(rows.Err())
	}
	started := time.Now()
	rows.Close()
	if time.Since(started) > time.Second {
		t.Fatal("close drained the unused page instead of cancelling it")
	}
	if err := store.raw.Ping(context.Background()); err != nil {
		t.Fatal("pool did not recover:", err)
	}
}

func TestQueryDeadlineAndCancellationIntegration(t *testing.T) {
	store := integrationStore(t)
	const slow = "SELECT sleepEachRow(1) FROM numbers(3) SETTINGS max_block_size = 1"
	deadline, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := store.exec(deadline, slow); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline: %v", err)
	}
	cancelled, stop := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, stop)
	started := time.Now()
	if err := store.exec(cancelled, slow); !errors.Is(err, context.Canceled) || time.Since(started) > 2*time.Second {
		t.Fatalf("cancellation after %s: %v", time.Since(started), err)
	}
	// The pool recovers.
	if err := store.exec(context.Background(), "SELECT 1"); err != nil {
		t.Fatal(err)
	}
}

func TestAuthenticationFailureNamesOnlyTheCodeIntegration(t *testing.T) {
	configuration := integrationStore(t).raw.Config()
	configuration.Username, configuration.Password = "default", "wrong-private-password"
	connection, err := client.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	err = connection.Ping(context.Background())
	var serverError *client.ServerError
	if !errors.As(err, &serverError) || (serverError.Code != 516 && serverError.Code != 194 && serverError.Code != 193) {
		t.Fatalf("authentication failure = %v", err)
	}
}

func TestStatusOfAMissingDatabaseDoesNotCreateItIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	configuration := store.raw.Config()
	configuration.Database += "_absent"
	connection, err := client.New(configuration, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = connection.Close() }()
	state, err := schema.New(connection).MigrationStatus(ctx)
	if err != nil || state.Version != 0 || len(state.Pending) == 0 {
		t.Fatalf("status = %+v, %v", state, err)
	}
	if created := store.count(t, "SELECT count() FROM system.databases WHERE name = '"+configuration.Database+"'"); created != 0 {
		t.Fatal("reading status created the database")
	}
}

func TestNullableColumnsAndNanosecondsRoundTripIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	at := time.Now().UTC().Truncate(time.Second).Add(-time.Minute).Add(123456789 * time.Nanosecond)
	value, count, sum := 2.5, int64(math.MaxInt64), 1e300
	gauge := telemetry.MetricDataPoint{ID: telemetry.DeterministicID(at, "gauge"), ProjectID: testProject, EnvironmentID: testEnvironment,
		MetricName: "queue.depth", MetricType: telemetry.MetricTypeGauge, ServiceName: "api", OccurredAt: at, Value: &value}
	histogram := telemetry.MetricDataPoint{ID: telemetry.DeterministicID(at, "histogram"), ProjectID: testProject, EnvironmentID: testEnvironment,
		MetricName: "latency", MetricType: telemetry.MetricTypeHistogram, ServiceName: "api", OccurredAt: at, StartedAt: at.Add(-time.Minute),
		HistCount: &count, HistSum: &sum}
	if err := store.StoreMetrics(ctx, testProject, testEnvironment, []telemetry.MetricDataPoint{gauge, histogram}); err != nil {
		t.Fatal(err)
	}
	points, err := store.ListMetricPoints(ctx, testProject, analysis.Filter{EnvironmentID: testEnvironment, From: at, To: at, Limit: 10})
	if err != nil || len(points) != 2 {
		t.Fatalf("points = %+v, %v", points, err)
	}
	byName := map[string]analysis.MetricPoint{}
	for _, point := range points {
		byName[point.Name] = point
		if !point.OccurredAt.Equal(at) || point.OccurredAt.Location() != time.UTC {
			t.Errorf("%s occurred_at = %s, want %s UTC", point.Name, point.OccurredAt, at)
		}
	}
	read := byName["queue.depth"]
	if read.Value == nil || *read.Value != value || read.Count != nil || read.Sum != nil {
		t.Errorf("gauge = %+v", read)
	}
	read = byName["latency"]
	if read.Value != nil || read.Count == nil || *read.Count != count || read.Sum == nil || *read.Sum != sum {
		t.Errorf("histogram = %+v", read)
	}
}

// Reads of an empty project aggregate nothing, which ClickHouse answers with defaults and NaN.
func TestEmptyProjectReadsIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	now := time.Now().UTC()
	for _, window := range []time.Duration{30 * time.Minute, 2 * time.Hour} {
		performance, err := store.RequestPerformance(ctx, testProject, query.PerformanceFilter{EnvironmentID: testEnvironment, From: now.Add(-window), To: now, Limit: 10})
		if err != nil || performance.Summary.Requests != 0 || performance.Summary.P95LatencyNanos != 0 || performance.Summary.P99LatencyNanos != 0 {
			t.Fatalf("performance of nothing = %+v, %v", performance.Summary, err)
		}
	}
	filter := analysis.Filter{EnvironmentID: testEnvironment, From: now.Add(-time.Hour), To: now, Limit: 10}
	if spans, orphans, points, err := store.SignalQuality(ctx, testProject, filter); err != nil || spans+orphans+points != 0 {
		t.Fatalf("signal quality of nothing = %d %d %d, %v", spans, orphans, points, err)
	}
	if logs, uncorrelated, err := store.LogQuality(ctx, testProject, testEnvironment, "", filter.From, filter.To); err != nil || logs+uncorrelated != 0 {
		t.Fatalf("log quality of nothing = %d %d, %v", logs, uncorrelated, err)
	}
	if spans, more, err := store.GetTrace(ctx, testProject, testEnvironment, pagingTraceID, query.SpanPage{Limit: 10}); err != nil || more || len(spans) != 0 {
		t.Fatalf("trace of nothing = %+v, %t, %v", spans, more, err)
	}
}

func TestEveryCompressionRoundTripsIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	for _, compression := range []string{config.ClickHouseCompressionLZ4, config.ClickHouseCompressionZSTD, config.ClickHouseCompressionNone} {
		configuration := store.raw.Config()
		configuration.Compression = compression
		other, err := clickhouse.New(configuration, nil)
		if err != nil {
			t.Fatal(err)
		}
		log := testLog(time.Now().UTC(), "compression-"+compression)
		if err := other.StoreLogs(ctx, testProject, testEnvironment, []telemetry.Event{log}); err != nil {
			t.Fatal(compression, err)
		}
		if row, err := other.GetLog(ctx, testProject, testEnvironment, log.ID); err != nil || row.EventID != log.ID {
			t.Fatalf("%s read back %+v, %v", compression, row, err)
		}
		other.Close()
	}
}
