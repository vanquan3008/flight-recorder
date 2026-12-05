package client_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// A constraint makes the server refuse the batch after the rows were sent.
func TestRefusedInsertIsUnconfirmedNotRetriedAndNotLeakedIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	if err := store.Exec(ctx, "ALTER TABLE tracepilot_log_records ADD CONSTRAINT private_rule CHECK event_name = 'private-allowed'"); err != nil {
		t.Fatal(err)
	}
	log := chtest.Log(time.Now().UTC(), "refused")
	log.LogBody = "private-telemetry-body"
	err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, []telemetry.Event{log})
	var serverError *client.ServerError
	if !errors.Is(err, client.ErrInsertUnconfirmed) || !errors.As(err, &serverError) || serverError.Code != 469 {
		t.Fatalf("a refused insert = %v", err)
	}
	if errors.Is(err, telemetry.ErrInvalidEvent) || strings.Contains(err.Error(), "private") {
		t.Fatalf("a server refusal must stay retryable and quote nothing: %v", err)
	}
	if stored := store.Count(t, "SELECT count() FROM tracepilot_log_records"); stored != 0 {
		t.Fatalf("refused rows stored = %d", stored)
	}
	if err := store.Exec(ctx, "SYSTEM FLUSH LOGS"); err != nil {
		t.Fatal(err)
	}
	attempts := store.Count(t, "SELECT count() FROM system.asynchronous_insert_log WHERE database = currentDatabase() AND table = 'tracepilot_log_records'")
	if attempts != 1 {
		t.Fatalf("insert attempts on the server = %d, want the client to send the batch once", attempts)
	}
}

// The failure arrives after rows have already been delivered.
func TestResultCutByAServerFailureIsNotReturnedIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	const failing = "SELECT toInt64(number + throwIf(number = 50000, 'private-detail')) AS n FROM numbers(100000) SETTINGS max_block_size = 1000"
	type numbered struct {
		N int64 `ch:"n"`
	}
	rows, err := store.Raw.Query(ctx, failing, nil, nil)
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
	buffered, err := client.QueryRows[numbered](ctx, store.Raw, failing, nil)
	var serverError *client.ServerError
	if buffered != nil || !errors.As(err, &serverError) || serverError.Code != 395 {
		t.Fatalf("a cut result returned %d rows, %v", len(buffered), err)
	}
}
