package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
)

// benchBatch is the number of rows each ingestion benchmark writes per operation.
const benchBatch = 1000

func benchEvents(at time.Time, round int, build func(time.Time, string) telemetry.Event) []telemetry.Event {
	events := make([]telemetry.Event, benchBatch)
	for index := range events {
		events[index] = build(at.Add(time.Duration(index)*time.Microsecond), fmt.Sprintf("bench-%d-%d", round, index))
	}
	return events
}

// The ingestion benchmarks include building the batch, which is the same for every transport.
func benchmarkInsert(b *testing.B, build func(time.Time, string) telemetry.Event, write func(*testStore, []telemetry.Event) error) {
	store := integrationStore(b)
	at := time.Now().UTC().Add(-time.Hour)
	b.ReportAllocs()
	round := 0
	for b.Loop() {
		round++
		if err := write(store, benchEvents(at, round, build)); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(round*benchBatch)/b.Elapsed().Seconds(), "rows/s")
}

func BenchmarkStoreSpans(b *testing.B) {
	benchmarkInsert(b, testSpan, func(store *testStore, events []telemetry.Event) error {
		return store.StoreSpans(context.Background(), testProject, testEnvironment, events)
	})
}

func BenchmarkStoreLogs(b *testing.B) {
	benchmarkInsert(b, testLog, func(store *testStore, events []telemetry.Event) error {
		return store.StoreLogs(context.Background(), testProject, testEnvironment, events)
	})
}

func BenchmarkListLogs(b *testing.B) {
	store := integrationStore(b)
	at := time.Now().UTC().Add(-time.Hour)
	for round := range 20 {
		if err := store.StoreLogs(context.Background(), testProject, testEnvironment, benchEvents(at, round, testLog)); err != nil {
			b.Fatal(err)
		}
	}
	filter := query.LogFilter{EnvironmentID: testEnvironment, From: at.Add(-time.Minute), To: at.Add(time.Minute), Limit: 200}
	b.ReportAllocs()
	for b.Loop() {
		rows, _, err := store.ListLogs(context.Background(), testProject, filter)
		if err != nil || len(rows) != 200 {
			b.Fatal(len(rows), err)
		}
	}
}

func BenchmarkGetTrace(b *testing.B) {
	store := integrationStore(b)
	at := time.Now().UTC().Add(-time.Hour)
	if err := store.StoreSpans(context.Background(), testProject, testEnvironment, benchEvents(at, 0, testSpan)); err != nil {
		b.Fatal(err)
	}
	trace := testSpan(at, "x").TraceID
	b.ReportAllocs()
	for b.Loop() {
		spans, _, err := store.GetTrace(context.Background(), testProject, testEnvironment, trace, query.SpanPage{Limit: 500})
		if err != nil || len(spans) != 500 {
			b.Fatal(len(spans), err)
		}
	}
}

func BenchmarkListTraces(b *testing.B) {
	store := integrationStore(b)
	at := time.Now().UTC().Add(-time.Hour)
	for round := range 20 {
		events := benchEvents(at, round, testSpan)
		for index := range events {
			events[index].TraceID = fmt.Sprintf("%016x%016x", round+1, index+1)
		}
		if err := store.StoreSpans(context.Background(), testProject, testEnvironment, events); err != nil {
			b.Fatal(err)
		}
	}
	filter := query.TraceFilter{EnvironmentID: testEnvironment, From: at.Add(-time.Minute), To: at.Add(time.Minute), Limit: 100}
	b.ReportAllocs()
	for b.Loop() {
		traces, err := store.ListTraces(context.Background(), testProject, filter)
		if err != nil || len(traces) != 101 {
			b.Fatal(len(traces), err)
		}
	}
}
