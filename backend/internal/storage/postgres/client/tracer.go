package client

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// Supported PostgreSQL operation labels exposed to metrics.
const (
	OperationSelect = "select"
	OperationInsert = "insert"
	OperationUpdate = "update"
	OperationDelete = "delete"
	OperationBatch  = "batch"
	OperationExec   = "exec"
)

type Observer interface {
	ObservePostgres(operation string, duration time.Duration, failed bool)
}

type traceContextKey struct{}

type traceSpan struct {
	operation string
	startedAt time.Time
}

type queryTracer struct {
	observer Observer
}

func (tracer queryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, traceContextKey{}, traceSpan{
		operation: classifySQL(data.SQL),
		startedAt: time.Now(),
	})
}

func (tracer queryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	span, ok := ctx.Value(traceContextKey{}).(traceSpan)
	if !ok || tracer.observer == nil {
		return
	}
	failed := data.Err != nil && !errors.Is(data.Err, pgx.ErrNoRows)
	tracer.observer.ObservePostgres(span.operation, time.Since(span.startedAt), failed)
}

func (tracer queryTracer) TraceBatchStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceBatchStartData) context.Context {
	return context.WithValue(ctx, traceContextKey{}, traceSpan{
		operation: OperationBatch,
		startedAt: time.Now(),
	})
}

func (tracer queryTracer) TraceBatchQuery(_ context.Context, _ *pgx.Conn, _ pgx.TraceBatchQueryData) {
}

func (tracer queryTracer) TraceBatchEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceBatchEndData) {
	span, ok := ctx.Value(traceContextKey{}).(traceSpan)
	if !ok || tracer.observer == nil {
		return
	}
	tracer.observer.ObservePostgres(span.operation, time.Since(span.startedAt), data.Err != nil)
}

func classifySQL(sql string) string {
	index := skipSQLNoise(sql, 0)
	for index < len(sql) && sql[index] == '(' {
		index = skipSQLNoise(sql, index+1)
	}
	keyword, next := readSQLWord(sql, index)
	switch {
	case strings.EqualFold(keyword, "with"):
		return classifyCTE(sql, next)
	default:
		if operation, ok := sqlOperationForKeyword(keyword); ok {
			return operation
		}
		return OperationExec
	}
}

func sqlOperationForKeyword(keyword string) (string, bool) {
	switch strings.ToLower(keyword) {
	case "select", "values", "table", "show":
		return OperationSelect, true
	case "insert":
		return OperationInsert, true
	case "update":
		return OperationUpdate, true
	case "delete":
		return OperationDelete, true
	default:
		return "", false
	}
}

func classifyCTE(sql string, index int) string {
	depth := 0
	sawCTEBody := false
	for index < len(sql) {
		index = skipSQLNoise(sql, index)
		if index >= len(sql) {
			break
		}
		switch sql[index] {
		case '(':
			depth++
			sawCTEBody = true
			index++
		case ')':
			if depth > 0 {
				depth--
			}
			index++
		case '\'', '"':
			index = skipQuoted(sql, index, sql[index])
		case ';':
			return OperationExec
		default:
			if isSQLWordChar(sql[index]) {
				word, next := readSQLWord(sql, index)
				if depth == 0 && sawCTEBody {
					if operation, ok := sqlOperationForKeyword(word); ok {
						return operation
					}
				}
				index = next
			} else {
				index++
			}
		}
	}
	return OperationExec
}

func skipSQLNoise(sql string, index int) int {
	for index < len(sql) {
		if unicode.IsSpace(rune(sql[index])) {
			index++
			continue
		}
		if strings.HasPrefix(sql[index:], "--") {
			if newline := strings.IndexByte(sql[index:], '\n'); newline >= 0 {
				index += newline + 1
				continue
			}
			return len(sql)
		}
		if strings.HasPrefix(sql[index:], "/*") {
			index = skipBlockComment(sql, index)
			continue
		}
		break
	}
	return index
}

func skipBlockComment(sql string, index int) int {
	depth := 0
	for index < len(sql) {
		if strings.HasPrefix(sql[index:], "/*") {
			depth++
			index += 2
			continue
		}
		if strings.HasPrefix(sql[index:], "*/") {
			depth--
			index += 2
			if depth == 0 {
				return index
			}
			continue
		}
		index++
	}
	return len(sql)
}

func skipQuoted(sql string, index int, quote byte) int {
	index++
	for index < len(sql) {
		if sql[index] == quote {
			if index+1 < len(sql) && sql[index+1] == quote {
				index += 2
				continue
			}
			return index + 1
		}
		index++
	}
	return len(sql)
}

func readSQLWord(sql string, index int) (string, int) {
	start := index
	for index < len(sql) && isSQLWordChar(sql[index]) {
		index++
	}
	return sql[start:index], index
}

func isSQLWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}
