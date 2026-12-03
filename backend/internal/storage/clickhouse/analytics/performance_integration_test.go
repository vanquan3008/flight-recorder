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

func TestRollupsServeLongPerformanceWindowsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	from := end.Add(-2 * time.Hour)
	var spans []telemetry.Event
	for index := range 120 {
		status := "OK"
		if index%10 == 0 {
			status = "ERROR"
		}
		spans = append(spans, chtest.ServerSpan(from.Add(time.Duration(index)*time.Minute+time.Second), fmt.Sprint("rollup", index), "api", time.Duration(index+1)*time.Millisecond, status))
	}
	if err := store.StoreSpans(ctx, chtest.Project, chtest.Environment, spans); err != nil {
		t.Fatal(err)
	}
	filter := query.PerformanceFilter{EnvironmentID: chtest.Environment, From: from, To: end, Limit: 10}
	raw, err := store.RequestPerformance(ctx, chtest.Project, filter)
	if err != nil || raw.Summary.Requests != 120 || raw.Summary.Errors != 12 {
		t.Fatalf("performance before rollups = %+v, %v", raw.Summary, err)
	}
	for {
		count, err := store.RefreshSpanRollups(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			break
		}
	}
	if count, err := store.RefreshSpanRollups(ctx); err != nil || count != 0 {
		t.Fatalf("clean minutes were recomputed: %d, %v", count, err)
	}
	rolled, err := store.RequestPerformance(ctx, chtest.Project, filter)
	if err != nil || rolled.Summary.Requests != 120 || rolled.Summary.Errors != 12 || len(rolled.Endpoints) != 1 || rolled.Endpoints[0].Endpoint != "GET /orders" {
		t.Fatalf("performance from rollups = %+v, %v", rolled, err)
	}
	if rolled.Summary.AverageLatencyNanos != raw.Summary.AverageLatencyNanos || rolled.Summary.P95LatencyNanos == 0 {
		t.Fatalf("rollups changed the averages: raw=%+v rolled=%+v", raw.Summary, rolled.Summary)
	}
	late := chtest.ServerSpan(from.Add(30*time.Minute+30*time.Second), "late", "api", time.Millisecond, "OK")
	if err := store.StoreSpans(ctx, chtest.Project, chtest.Environment, []telemetry.Event{late}); err != nil {
		t.Fatal(err)
	}
	if again, err := store.RequestPerformance(ctx, chtest.Project, filter); err != nil || again.Summary.Requests != 121 {
		t.Fatalf("a late span in a rolled-up minute was missed: %+v, %v", again.Summary, err)
	}
	if count, err := store.RefreshSpanRollups(ctx); err != nil || count != 1 {
		t.Fatalf("the late span's minute was not marked dirty: %d, %v", count, err)
	}
	if again, err := store.RequestPerformance(ctx, chtest.Project, filter); err != nil || again.Summary.Requests != 121 {
		t.Fatalf("the recomputed minute changed the total: %+v, %v", again.Summary, err)
	}
}

func TestPerformanceRetentionCutsThroughCleanMinuteIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	end := time.Now().UTC().Truncate(time.Minute)
	from := end.Add(-2 * time.Hour)
	chtest.StoreSpans(t, store,
		chtest.ServerSpan(from.Add(time.Second), "expired", "api", 100*time.Millisecond, "ERROR"),
		chtest.ServerSpan(from.Add(40*time.Second), "retained", "api", 10*time.Millisecond, "OK"),
		chtest.ServerSpan(from.Add(2*time.Minute), "next-minute", "api", 20*time.Millisecond, "ERROR"))
	filter := query.PerformanceFilter{EnvironmentID: chtest.Environment, From: from, To: end, Since: from.Add(30 * time.Second), Limit: 10}
	raw, err := store.RequestPerformance(ctx, chtest.Project, filter)
	if err != nil || raw.Summary.Requests != 2 || raw.Summary.Errors != 1 || raw.Summary.AverageLatencyNanos != int64(15*time.Millisecond) {
		t.Fatalf("performance before rollups = %+v, %v", raw.Summary, err)
	}
	if count, err := store.RefreshSpanRollups(ctx); err != nil || count != 2 {
		t.Fatalf("refresh rollups = %d, %v", count, err)
	}
	rolled, err := store.RequestPerformance(ctx, chtest.Project, filter)
	if err != nil || rolled.Summary.Requests != raw.Summary.Requests || rolled.Summary.Errors != raw.Summary.Errors ||
		rolled.Summary.AverageLatencyNanos != raw.Summary.AverageLatencyNanos || rolled.Series[0].Requests != raw.Series[0].Requests {
		t.Fatalf("performance before rollups = %+v, after = %+v, %v", raw.Summary, rolled.Summary, err)
	}
}
