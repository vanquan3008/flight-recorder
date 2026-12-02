package traces_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/client"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// Without a page budget, a result over the limit fails instead of being cut short.
func TestOversizedTracePageWithoutABudgetFailsIntegration(t *testing.T) {
	store := chtest.New(t)
	attributes := make(map[string]any, 24)
	for index := range 24 {
		attributes[fmt.Sprintf("test.attribute.%02d", index)] = strings.Repeat("x", 3<<10)
	}
	seedLargeTrace(t, store, 500, attributes)
	spans, more, err := store.GetTrace(context.Background(), chtest.Project, chtest.Environment, chtest.PagingTraceID, query.SpanPage{Limit: 500})
	if !errors.Is(err, client.ErrResultTooLarge) || spans != nil || more {
		t.Fatalf("got %d spans, more = %t, err = %v, want a size failure", len(spans), more, err)
	}
}
