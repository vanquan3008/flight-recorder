package client

import (
	"context"
	"errors"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/query"
)

func TestReadBudgetsCannotBeDisabledByStreamingOverrides(t *testing.T) {
	client := &Client{configuration: config.ClickHouseConfig{QueryMaxMemoryBytes: 64 << 20, QueryMaxThreads: 1}}
	settings := client.readSettings(Settings{"max_memory_usage": 0, "result_overflow_mode": "break", "max_block_size": 100})
	if settings["max_memory_usage"] != int64(64<<20) || settings["max_threads"] != int64(1) {
		t.Fatalf("configured budgets were weakened: %v", settings)
	}
	if settings["result_overflow_mode"] != "throw" || settings["max_block_size"] != 100 {
		t.Fatalf("stream settings must preserve strict overflow handling: %v", settings)
	}
	for _, key := range []string{"max_bytes_to_read", "max_bytes_in_join", "max_rows_to_group_by"} {
		if settings[key].(int64) <= 0 {
			t.Fatalf("%s is unlimited: %v", key, settings)
		}
	}
}

func TestQueryLimitErrorsKeepCodesWithoutTelemetry(t *testing.T) {
	for _, code := range []int32{241, codeTooManyRows, codeTooManyBytes, codeTooManyRowsOrBytes} {
		err := safeError(context.Background(), &clickhouse.Exception{Code: code, Message: "private payload"}, "query failed")
		var serverError *ServerError
		if !errors.Is(err, query.ErrResourceLimit) || !errors.As(err, &serverError) || serverError.Code != code {
			t.Fatalf("limit code %d lost identity: %v", code, err)
		}
	}
}
