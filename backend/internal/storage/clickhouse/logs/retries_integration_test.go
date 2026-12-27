package logs_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// Pages show each log once and none too few while the copies an exporter retried are still unmerged,
// including logs that share one timestamp.
func TestPagesSkipUnmergedRetriesIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	if err := store.Exec(ctx, "SYSTEM STOP MERGES tracepilot_log_records"); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Second)
	var events []telemetry.Event
	for index := range 23 {
		events = append(events, chtest.Log(at.Add(time.Duration(index/4)*time.Nanosecond), fmt.Sprint("retry-", index)))
	}
	const copies = 4
	for range copies {
		if err := store.StoreLogs(ctx, chtest.Project, chtest.Environment, events); err != nil {
			t.Fatal(err)
		}
	}
	if stored := store.Count(t, "SELECT count() FROM tracepilot_log_records"); stored != int64(copies*len(events)) {
		t.Fatalf("stored %d rows; the test needs every copy unmerged", stored)
	}
	for _, limit := range []int{1, 2, 5, 23, 50} {
		filter := query.LogFilter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), Limit: limit}
		seen, previous := map[string]bool{}, time.Time{}
		for page := 0; ; page++ {
			rows, more, err := store.ListLogs(ctx, chtest.Project, filter)
			if err != nil {
				t.Fatal(err)
			}
			if want := min(limit, len(events)-page*limit); len(rows) != want || more != (len(events) > (page+1)*limit) {
				t.Fatalf("limit %d, page %d: %d logs, more=%t; want %d", limit, page, len(rows), more, want)
			}
			for _, row := range rows {
				if seen[row.EventID] || (!previous.IsZero() && row.OccurredAt.After(previous)) {
					t.Fatalf("limit %d: log %s repeated or out of order", limit, row.EventID)
				}
				seen[row.EventID], previous = true, row.OccurredAt
			}
			if !more {
				break
			}
			filter.Before, filter.CursorID = rows[len(rows)-1].OccurredAt, rows[len(rows)-1].EventID
		}
		if len(seen) != len(events) {
			t.Fatalf("limit %d: read %d of %d logs", limit, len(seen), len(events))
		}
	}
}
