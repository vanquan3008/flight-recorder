package client_test

import (
	"context"
	"errors"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestQueryGroupBudgetRejectsRatherThanReturningPartialRowsIntegration(t *testing.T) {
	fixture := chtest.New(t)
	cfg := fixture.Raw.Config()
	cfg.QueryMaxGroups = 2
	limited, err := client.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = limited.Close() })
	type row struct {
		Value uint64 `ch:"value"`
		Count uint64 `ch:"count"`
	}
	rows, err := client.QueryRows[row](context.Background(), limited, "SELECT number AS value, count() AS count FROM numbers(100) GROUP BY number", nil)
	if !errors.Is(err, query.ErrResourceLimit) || rows != nil {
		t.Fatalf("group overflow must fail instead of returning partial success: rows=%v error=%v", rows, err)
	}
}
