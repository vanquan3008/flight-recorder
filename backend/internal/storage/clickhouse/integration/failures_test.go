package integration

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
)

// A constraint makes the server refuse the batch after the rows were sent.
func TestRefusedInsertIsUnconfirmedNotRetriedAndNotLeakedIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	if err := store.exec(ctx, "ALTER TABLE tracepilot_log_records ADD CONSTRAINT private_rule CHECK event_name = 'private-allowed'"); err != nil {
		t.Fatal(err)
	}
	log := testLog(time.Now().UTC(), "refused")
	log.LogBody = "private-telemetry-body"
	err := store.StoreLogs(ctx, testProject, testEnvironment, []telemetry.Event{log})
	var serverError *client.ServerError
	if !errors.Is(err, client.ErrInsertUnconfirmed) || !errors.As(err, &serverError) || serverError.Code != 469 {
		t.Fatalf("a refused insert = %v", err)
	}
	if errors.Is(err, telemetry.ErrInvalidEvent) || strings.Contains(err.Error(), "private") {
		t.Fatalf("a server refusal must stay retryable and quote nothing: %v", err)
	}
	if stored := store.count(t, "SELECT count() FROM tracepilot_log_records"); stored != 0 {
		t.Fatalf("refused rows stored = %d", stored)
	}
	if err := store.exec(ctx, "SYSTEM FLUSH LOGS"); err != nil {
		t.Fatal(err)
	}
	attempts := store.count(t, "SELECT count() FROM system.asynchronous_insert_log WHERE database = currentDatabase() AND table = 'tracepilot_log_records'")
	if attempts != 1 {
		t.Fatalf("insert attempts on the server = %d, want the client to send the batch once", attempts)
	}
}

// The failure arrives after rows have already been delivered.
func TestResultCutByAServerFailureIsNotReturnedIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	const failing = "SELECT toInt64(number + throwIf(number = 50000, 'private-detail')) AS n FROM numbers(100000) SETTINGS max_block_size = 1000"
	type numbered struct {
		N int64 `ch:"n"`
	}
	rows, err := store.raw.Query(ctx, failing, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	read := 0
	for rows.Next() {
		read++
	}
	streamError := rows.Err()
	rows.Close()
	if read == 0 || streamError == nil || strings.Contains(streamError.Error(), "private") {
		t.Fatalf("read %d rows, then %v; want rows followed by a failure that quotes nothing", read, streamError)
	}
	buffered, err := client.QueryRows[numbered](ctx, store.raw, failing, nil)
	var serverError *client.ServerError
	if buffered != nil || !errors.As(err, &serverError) || serverError.Code != 395 {
		t.Fatalf("a cut result returned %d rows, %v", len(buffered), err)
	}
}

func TestDirtyMigrationBlocksMigrateAndReadyIntegration(t *testing.T) {
	store, ctx := integrationStore(t), context.Background()
	state, err := store.MigrationStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.exec(ctx, "TRUNCATE TABLE tracepilot_schema_migrations"); err != nil {
		t.Fatal(err)
	}
	if err := store.exec(ctx, fmt.Sprintf("INSERT INTO tracepilot_schema_migrations VALUES (%d, true)", state.Target)); err != nil {
		t.Fatal(err)
	}
	dirty, err := store.MigrationStatus(ctx)
	if err != nil || !dirty.Dirty || dirty.Version != state.Target {
		t.Fatalf("status = %+v, %v", dirty, err)
	}
	if err := store.Migrate(ctx); err == nil || !strings.Contains(err.Error(), "repair") {
		t.Fatalf("migrate over a dirty journal = %v", err)
	}
	if err := store.Ready(ctx); err == nil {
		t.Fatal("a dirty schema passed readiness")
	}
}

// Without a page budget, a result over the limit fails instead of being cut short.
func TestOversizedTracePageWithoutABudgetFailsIntegration(t *testing.T) {
	store := integrationStore(t)
	attributes := make(map[string]any, 24)
	for index := range 24 {
		attributes[fmt.Sprintf("test.attribute.%02d", index)] = strings.Repeat("x", 3<<10)
	}
	seedLargeTrace(t, store, 500, attributes)
	spans, more, err := store.GetTrace(context.Background(), testProject, testEnvironment, pagingTraceID, query.SpanPage{Limit: 500})
	if !errors.Is(err, client.ErrResultTooLarge) || spans != nil || more {
		t.Fatalf("got %d spans, more = %t, err = %v, want a size failure", len(spans), more, err)
	}
}
