package logs_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/query"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
)

func BenchmarkStoreLogs(b *testing.B) {
	chtest.BenchmarkInsert(b, chtest.Log, func(store *chtest.Fixture, events []telemetry.Event) error {
		return store.StoreLogs(context.Background(), chtest.Project, chtest.Environment, events)
	})
}

func BenchmarkListLogs(b *testing.B) {
	store := chtest.New(b)
	at := time.Now().UTC().Add(-time.Hour)
	for round := range 20 {
		if err := store.StoreLogs(context.Background(), chtest.Project, chtest.Environment, chtest.Events(at, round, chtest.Log)); err != nil {
			b.Fatal(err)
		}
	}
	filter := query.LogFilter{EnvironmentID: chtest.Environment, From: at.Add(-time.Minute), To: at.Add(time.Minute), Limit: 200}
	b.ReportAllocs()
	for b.Loop() {
		rows, _, err := store.ListLogs(context.Background(), chtest.Project, filter)
		if err != nil || len(rows) != 200 {
			b.Fatal(len(rows), err)
		}
	}
}
