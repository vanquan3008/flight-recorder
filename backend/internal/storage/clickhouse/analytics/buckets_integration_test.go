package analytics_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestRollupsPreservePerformanceBucketBoundaries(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	from := time.Now().UTC().Truncate(time.Minute).Add(-3 * time.Hour)
	var spans []telemetry.Event
	for index, offset := range []time.Duration{70, 110, 130, 170, 250, 290} {
		spans = append(spans, chtest.ServerSpan(from.Add(offset*time.Second), fmt.Sprint("bucket", index), "api", time.Duration(index+1)*time.Millisecond, "OK"))
	}
	if err := store.StoreSpans(ctx, chtest.Project, chtest.Environment, spans); err != nil {
		t.Fatal(err)
	}
	filters := []query.PerformanceFilter{
		{EnvironmentID: chtest.Environment, From: from.Add(30 * time.Second), To: from.Add(2*time.Hour + 30*time.Second), Limit: 10},
		{EnvironmentID: chtest.Environment, From: from, To: from.Add(90*time.Minute + time.Second), Limit: 10},
	}
	raw := make([]query.RequestPerformance, len(filters))
	for index, filter := range filters {
		var err error
		raw[index], err = store.RequestPerformance(ctx, chtest.Project, filter)
		if err != nil || raw[index].Summary.Requests != 6 {
			t.Fatalf("raw performance = %+v, %v", raw[index], err)
		}
	}
	// Allow the five-second safety watermark to pass, then confirm minutes are clean.
	deadline := time.Now().Add(15 * time.Second)
	for {
		count, err := store.RefreshSpanRollups(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rollup minutes did not become clean")
		}
		time.Sleep(200 * time.Millisecond)
	}
	for index, filter := range filters {
		rolled, err := store.RequestPerformance(ctx, chtest.Project, filter)
		if err != nil || rolled.Summary.Requests != raw[index].Summary.Requests {
			t.Fatalf("rolled performance = %+v, %v", rolled, err)
		}
		for bucket, want := range raw[index].Series {
			got := rolled.Series[bucket]
			if got.Requests != want.Requests || got.Errors != want.Errors || got.AverageLatencyNanos != want.AverageLatencyNanos {
				t.Errorf("filter %d bucket %d: raw=%+v rolled=%+v", index, bucket, want, got)
			}
		}
	}
}
