package traces_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func TestTraceReadsIntegration(t *testing.T) {
	store, ctx := chtest.New(t), context.Background()
	at := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	root, _, dbCall := chtest.ReadFixture(t, store, at)
	window := query.TraceFilter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), To: at.Add(time.Minute), Limit: 10}
	traces, err := store.ListTraces(ctx, chtest.Project, window)
	if err != nil || len(traces) != 2 {
		t.Fatalf("traces = %+v, %v", traces, err)
	}
	var main query.TraceSummary
	for _, trace := range traces {
		if trace.TraceID == root.TraceID {
			main = trace
		}
	}
	if main.SpanCount != 3 || main.ErrorCount != 1 || main.RootService != "api" || main.DurationNanos != int64(40*time.Millisecond) {
		t.Fatalf("summary = %+v", main)
	}
	filtered := window
	filtered.Service, filtered.Limit = "orders", 1
	if page, err := store.ListTraces(ctx, chtest.Project, filtered); err != nil || len(page) != 1 || page[0].TraceID != root.TraceID {
		t.Fatalf("service filter = %+v, %v", page, err)
	}
	minimum := int64(35 * time.Millisecond)
	filtered = window
	filtered.MinDurationNs = &minimum
	if page, err := store.ListTraces(ctx, chtest.Project, filtered); err != nil || len(page) != 1 || page[0].TraceID != root.TraceID {
		t.Fatalf("duration filter = %+v, %v", page, err)
	}
	filtered = window
	filtered.Before, filtered.CursorID = traces[0].CursorAt, traces[0].TraceID
	if page, err := store.ListTraces(ctx, chtest.Project, filtered); err != nil || len(page) != 1 || page[0].TraceID == traces[0].TraceID {
		t.Fatalf("cursor page = %+v, %v", page, err)
	}

	spans, more, err := store.GetTrace(ctx, chtest.Project, chtest.Environment, root.TraceID, query.SpanPage{Limit: 2})
	if err != nil || len(spans) != 2 || !more || spans[0].SpanID != root.SpanID {
		t.Fatalf("first span page = %+v, more=%t, %v", spans, more, err)
	}
	last := spans[1]
	rest, more, err := store.GetTrace(ctx, chtest.Project, chtest.Environment, root.TraceID, query.SpanPage{Limit: 2, AfterStartedAt: last.StartedAt, AfterEventID: last.EventID})
	if err != nil || len(rest) != 1 || more || rest[0].SpanID != dbCall.SpanID || rest[0].DurationNanos != int64(250*time.Microsecond) {
		t.Fatalf("second span page = %+v, more=%t, %v", rest, more, err)
	}
	if missing, more, err := store.GetTrace(ctx, chtest.Project, chtest.Environment, "cccccccccccccccccccccccccccccccc", query.SpanPage{Limit: 2}); err != nil || len(missing) != 0 || more {
		t.Fatalf("missing trace = %+v, %t, %v", missing, more, err)
	}
}
