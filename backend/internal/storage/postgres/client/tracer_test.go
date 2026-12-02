package client

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

type recordedPostgresOp struct {
	operation string
	duration  time.Duration
	failed    bool
}

type spyObserver struct {
	ops []recordedPostgresOp
}

func (spy *spyObserver) ObservePostgres(operation string, duration time.Duration, failed bool) {
	spy.ops = append(spy.ops, recordedPostgresOp{operation: operation, duration: duration, failed: failed})
}

func TestClassifySQL(t *testing.T) {
	for _, tc := range []struct {
		name string
		sql  string
		want string
	}{
		{name: "select", sql: "SELECT * FROM users", want: OperationSelect},
		{name: "sqlc commented insert", sql: "-- name: InsertUser :one\nINSERT INTO users VALUES ($1)", want: OperationInsert},
		{name: "block commented update", sql: "/* /* nested */ */\n  update users set name = 'a'", want: OperationUpdate},
		{name: "delete", sql: "DELETE FROM sessions WHERE id = $1", want: OperationDelete},
		{name: "cte select", sql: "WITH w AS (SELECT 1) SELECT * FROM w", want: OperationSelect},
		{name: "cte update", sql: "WITH claim AS (SELECT id FROM jobs) UPDATE jobs SET status = 'ok' FROM claim", want: OperationUpdate},
		{name: "cte insert", sql: "WITH p AS (INSERT INTO projects VALUES (1) RETURNING id) INSERT INTO envs SELECT id FROM p", want: OperationInsert},
		{name: "parenthesized select", sql: "(SELECT 1) UNION (SELECT 2)", want: OperationSelect},
		{name: "begin transaction", sql: "begin", want: OperationExec},
		{name: "empty ping", sql: "   -- ping\n", want: OperationExec},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifySQL(tc.sql); got != tc.want {
				t.Fatalf("classifySQL(%q) = %q, want %q", tc.sql, got, tc.want)
			}
		})
	}
}

func TestQueryTracerRecordsQueryAndBatchOutcomes(t *testing.T) {
	observer := &spyObserver{}
	tracer := queryTracer{observer: observer}

	ctx := tracer.TraceQueryStart(context.Background(), nil, pgx.TraceQueryStartData{
		SQL: "-- name: GetUser :one\nSELECT id FROM users WHERE id = $1",
	})
	tracer.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{Err: pgx.ErrNoRows})

	errCtx := tracer.TraceQueryStart(context.Background(), nil, pgx.TraceQueryStartData{
		SQL: "INSERT INTO users (id) VALUES ($1)",
	})
	tracer.TraceQueryEnd(errCtx, nil, pgx.TraceQueryEndData{Err: errors.New("constraint violation")})

	batchCtx := tracer.TraceBatchStart(context.Background(), nil, pgx.TraceBatchStartData{})
	tracer.TraceBatchEnd(batchCtx, nil, pgx.TraceBatchEndData{})

	if len(observer.ops) != 3 {
		t.Fatalf("got %d observed ops, want 3", len(observer.ops))
	}
	if observer.ops[0].operation != OperationSelect || observer.ops[0].failed {
		t.Fatalf("select with ErrNoRows should succeed, got %+v", observer.ops[0])
	}
	if observer.ops[1].operation != OperationInsert || !observer.ops[1].failed {
		t.Fatalf("failed insert mismatch: %+v", observer.ops[1])
	}
	if observer.ops[2].operation != OperationBatch || observer.ops[2].failed {
		t.Fatalf("batch mismatch: %+v", observer.ops[2])
	}
}
