package traces_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

// seedLargeTrace stores count spans of one trace. Spans share start times in
// threes, which is where a cursor on the timestamp alone would skip or repeat rows.
func seedLargeTrace(t *testing.T, store *chtest.Fixture, count int, attributes map[string]any) []string {
	t.Helper()
	base := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	ids := make([]string, 0, count)
	var spans []telemetry.Event
	for index := range count {
		span := chtest.FlowSpan("api", base.Add(time.Duration(index/3)*time.Millisecond), fmt.Sprintf("%016x", index+1), "")
		span.TraceID, span.RecordAttributes = chtest.PagingTraceID, attributes
		spans, ids = append(spans, span), append(ids, span.ID)
	}
	// Keep fixture inserts bounded under -race. The read still spans the full trace.
	for batch := range slices.Chunk(spans, 64) {
		chtest.StoreSpans(t, store, batch...)
	}
	return ids
}

// readAllPages follows the cursor the way a client does and returns the span IDs in order.
func readAllPages(t *testing.T, store *chtest.Fixture, limit int, maxBytes int64) (ids []string, pages int) {
	t.Helper()
	page := query.SpanPage{Limit: limit, MaxBytes: maxBytes}
	for {
		spans, more, err := store.GetTrace(context.Background(), chtest.Project, chtest.Environment, chtest.PagingTraceID, page)
		if err != nil {
			t.Fatal(err)
		}
		if len(spans) == 0 || len(spans) > limit {
			t.Fatalf("page %d holds %d spans, limit %d", pages, len(spans), limit)
		}
		pages++
		for _, span := range spans {
			ids = append(ids, span.EventID)
		}
		if !more {
			return ids, pages
		}
		last := spans[len(spans)-1]
		page.AfterStartedAt, page.AfterEventID = last.StartedAt, last.EventID
	}
}

func TestTracePagesCoverEverySpanOnceInOrderIntegration(t *testing.T) {
	store := chtest.New(t)
	stored := seedLargeTrace(t, store, 1203, map[string]any{"padding": "x"})
	got, pages := readAllPages(t, store, 500, 8<<20)
	if pages != 3 || len(got) != len(stored) {
		t.Fatalf("pages=%d spans=%d, want 3 pages covering %d spans", pages, len(got), len(stored))
	}
	seen := map[string]bool{}
	for _, id := range got {
		if seen[id] {
			t.Fatalf("span %s was returned twice", id)
		}
		seen[id] = true
	}
	for _, id := range stored {
		if !seen[id] {
			t.Fatalf("span %s was never returned", id)
		}
	}
}

func TestTracePageByteBudgetIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	stored := seedLargeTrace(t, store, 60, map[string]any{"padding": strings.Repeat("x", 2000)})
	spans, more, err := store.GetTrace(ctx, chtest.Project, chtest.Environment, chtest.PagingTraceID, query.SpanPage{Limit: 500, MaxBytes: 12 << 10})
	if err != nil || len(spans) == 0 || len(spans) >= len(stored) || !more {
		t.Fatalf("got %d of %d spans, more=%t, %v; the byte budget must cut the page and say more follows", len(spans), len(stored), more, err)
	}
	if all, pages := readAllPages(t, store, 500, 12<<10); len(all) != len(stored) || pages < 2 {
		t.Fatalf("byte-limited paging returned %d of %d spans in %d pages", len(all), len(stored), pages)
	}
	if all, pages := readAllPages(t, store, 500, 1); len(all) != len(stored) || pages != len(stored) {
		t.Fatalf("a budget below one span returned %d spans in %d pages, want one span per page", len(all), pages)
	}
	other := "01900000-0000-7000-8000-0000000000ff"
	if spans, more, err := store.GetTrace(ctx, other, chtest.Environment, chtest.PagingTraceID, query.SpanPage{Limit: 500}); err != nil || len(spans) != 0 || more {
		t.Fatalf("another project read %d spans (more=%t, err=%v)", len(spans), more, err)
	}
}

func TestTracePageReturnsCursorWhenQueryExceedsWireLimitIntegration(t *testing.T) {
	store := chtest.New(t)
	const spans = 500
	attributes := make(map[string]any, 24)
	for index := range 24 {
		attributes[fmt.Sprintf("test.attribute.%02d", index)] = strings.Repeat("x", 3<<10)
	}
	stored := seedLargeTrace(t, store, spans, attributes)
	got, pages := readAllPages(t, store, spans, 8<<20)
	if len(got) != len(stored) || pages != 5 {
		t.Fatalf("oversized query returned %d of %d spans in %d pages, want 5", len(got), len(stored), pages)
	}
}

// pageTraces stores one single-span trace per duration, newest last, and
// returns their IDs newest first: the order a trace list shows them.
func pageTraces(t *testing.T, store *chtest.Fixture, now time.Time, durations []time.Duration) []string {
	t.Helper()
	spans := make([]telemetry.Event, 0, len(durations))
	ids := make([]string, len(durations))
	for index, duration := range durations {
		span := chtest.FlowSpan("api", now.Add(time.Duration(index-len(durations))*time.Minute), fmt.Sprintf("%016x", index+1), "")
		span.TraceID, span.Duration = fmt.Sprintf("%032x", index+1), duration
		spans = append(spans, span)
		ids[len(durations)-1-index] = span.TraceID
	}
	chtest.StoreSpans(t, store, spans...)
	return ids
}

func TestTraceListPagesWalkEveryTraceOnceNewestFirstIntegration(t *testing.T) {
	store := chtest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	want := pageTraces(t, store, now, []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond})
	filter := query.TraceFilter{EnvironmentID: chtest.Environment, From: now.Add(-time.Hour), To: now, Limit: 2}
	var got []string
	for range len(want) {
		traces, err := store.ListTraces(context.Background(), chtest.Project, filter)
		if err != nil {
			t.Fatal(err)
		}
		page := traces[:min(len(traces), filter.Limit)] // one row past the limit marks a further page
		for _, trace := range page {
			got = append(got, trace.TraceID)
		}
		if len(traces) <= filter.Limit {
			break
		}
		last := page[len(page)-1]
		filter.Before, filter.CursorID = last.CursorAt, last.TraceID
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("pages = %v, want %v", got, want)
	}
}

func TestTraceListDurationFilterLooksPastTheFirstPageIntegration(t *testing.T) {
	store := chtest.New(t)
	now := time.Now().UTC().Truncate(time.Second)
	// Only the oldest trace is slow, so a page cut before the duration filter would be empty.
	ids := pageTraces(t, store, now, []time.Duration{3 * time.Second, time.Millisecond, time.Millisecond, time.Millisecond})
	minimum := int64(time.Second)
	traces, err := store.ListTraces(context.Background(), chtest.Project, query.TraceFilter{
		EnvironmentID: chtest.Environment, From: now.Add(-time.Hour), To: now, MinDurationNs: &minimum, Limit: 1})
	if err != nil || len(traces) != 1 || traces[0].TraceID != ids[len(ids)-1] {
		t.Fatalf("traces = %+v, %v; want only the slow trace %s", traces, err, ids[len(ids)-1])
	}
}

func TestTraceSummaryWholeTraceWithinAnHourIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	root := chtest.FlowSpan("gateway", now, "1111111111111111", "")
	child := chtest.FlowSpan("worker", now.Add(-time.Second), "2222222222222222", root.SpanID)
	child.Status = "ERROR"
	far := chtest.FlowSpan("worker", now.Add(-3*time.Hour), "3333333333333333", "")
	chtest.StoreSpans(t, store, root, child, far)
	traces, err := store.ListTraces(ctx, chtest.Project, query.TraceFilter{EnvironmentID: chtest.Environment, Service: "worker", Status: "ERROR",
		From: child.Timestamp, To: child.Timestamp, Limit: 50})
	if err != nil || len(traces) != 1 || traces[0].SpanCount != 2 || traces[0].RootService != "gateway" ||
		traces[0].DurationNanos != int64(time.Second+root.Duration) {
		t.Fatalf("traces = %+v, %v; want the whole trace within an hour of the match, rooted at gateway", traces, err)
	}
}

func TestTraceSummaryExcludesExpiredSpansIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	cutoff := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second)
	root := chtest.FlowSpan("expired", cutoff.Add(-time.Second), "1111111111111111", "")
	root.Status = "ERROR"
	child := chtest.FlowSpan("retained", cutoff, "2222222222222222", root.SpanID)
	expired := chtest.FlowSpan("expired-only", cutoff.Add(-time.Second), "3333333333333333", "")
	expired.TraceID = "33333333333333333333333333333333"
	chtest.StoreSpans(t, store, root, child, expired)

	duration := child.Duration.Nanoseconds()
	for _, maxDuration := range []*int64{nil, &duration} {
		traces, err := store.ListTraces(ctx, chtest.Project, query.TraceFilter{
			EnvironmentID: chtest.Environment, From: cutoff.Add(-time.Minute), Since: cutoff, Limit: 10, MaxDurationNs: maxDuration,
		})
		if err != nil || len(traces) != 1 || traces[0].RootService != child.ServiceName || traces[0].SpanCount != 1 ||
			traces[0].ErrorCount != 0 || traces[0].DurationNanos != duration || !traces[0].StartedAt.Equal(cutoff) {
			t.Fatalf("trace summary with maxDuration=%v: %+v, %v", maxDuration, traces, err)
		}
	}
}
