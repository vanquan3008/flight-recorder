package chtest

import (
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

// Batch is the number of rows each ingestion benchmark writes per operation.
const Batch = 1000

func Events(at time.Time, round int, build func(time.Time, string) telemetry.Event) []telemetry.Event {
	events := make([]telemetry.Event, Batch)
	for index := range events {
		events[index] = build(at.Add(time.Duration(index)*time.Microsecond), fmt.Sprintf("bench-%d-%d", round, index))
	}
	return events
}

// The ingestion benchmarks include building the batch, which is the same for every transport.
func BenchmarkInsert(b *testing.B, build func(time.Time, string) telemetry.Event, write func(*Fixture, []telemetry.Event) error) {
	store := New(b)
	at := time.Now().UTC().Add(-time.Hour)
	b.ReportAllocs()
	round := 0
	for b.Loop() {
		round++
		if err := write(store, Events(at, round, build)); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(round*Batch)/b.Elapsed().Seconds(), "rows/s")
}
