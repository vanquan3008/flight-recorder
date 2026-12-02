package traces_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func BenchmarkStoreSpans(b *testing.B) {
	chtest.BenchmarkInsert(b, chtest.Span, func(store *chtest.Fixture, events []telemetry.Event) error {
		return store.StoreSpans(context.Background(), chtest.Project, chtest.Environment, events)
	})
}

func BenchmarkGetTrace(b *testing.B) {
	store := chtest.New(b)
	at := time.Now().UTC().Add(-time.Hour)
	if err := store.StoreSpans(context.Background(), chtest.Project, chtest.Environment, chtest.Events(at, 0, chtest.Span)); err != nil {
		b.Fatal(err)
	}
	trace := chtest.Span(at, "x").TraceID
	b.ReportAllocs()
	for b.Loop() {
		spans, _, err := store.GetTrace(context.Background(), chtest.Project, chtest.Environment, trace, query.SpanPage{Limit: 500})
		if err != nil || len(spans) != 500 {
			b.Fatal(len(spans), err)
		}
	}
}

func BenchmarkListTraces(b *testing.B) {
	store := chtest.New(b)
	at := time.Now().UTC().Add(-time.Hour)
	for round := range 20 {
		events := chtest.Events(at, round, chtest.Span)
		for index := range events {
			events[index].TraceID = fmt.Sprintf("%016x%016x", round+1, index+1)
		}
		if err := store.StoreSpans(context.Background(), chtest.Project, chtest.Environment, events); err != nil {
			b.Fatal(err)
		}
	}
	filter := query.TraceFilter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), To: at.Add(time.Minute), Limit: 100}
	b.ReportAllocs()
	for b.Loop() {
		traces, err := store.ListTraces(context.Background(), chtest.Project, filter)
		if err != nil || len(traces) != 101 {
			b.Fatal(len(traces), err)
		}
	}
}
