package incidents_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// BenchmarkStoreErrorEventsIntegration measures the incident writes of one ingest batch. "storm":
// every span fails, spread over a few distinct failures. "mixed": the failing spans of an ordinary
// batch, a few each of many distinct failures.
func BenchmarkStoreErrorEventsIntegration(b *testing.B) {
	for _, shape := range []struct {
		name                        string
		batchSize, distinctFailures int
	}{{"storm", 256, 8}, {"mixed", 24, 12}} {
		b.Run(shape.name, func(b *testing.B) { benchmarkStoreErrorEvents(b, shape.batchSize, shape.distinctFailures) })
	}
}

func benchmarkStoreErrorEvents(b *testing.B, batchSize, distinctFailures int) {
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		b.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	databaseURL := os.Getenv("TRACEPILOT_DATABASE_URL")
	if databaseURL == "" {
		b.Fatal("TRACEPILOT_DATABASE_URL is required")
	}
	database, openError := pgtest.Open(context.Background(), config.DatabaseConfig{URL: databaseURL, MaxConnections: 4, MaxConnectionLifetime: time.Minute, MaxConnectionIdleTime: time.Minute, HealthCheckPeriod: time.Minute})
	if openError != nil {
		b.Fatal(openError)
	}
	ingestion := config.IngestionConfig{
		ProjectID:       "01900000-0000-7000-8000-000000000511",
		ProjectSlug:     "error-benchmark",
		ProjectName:     "Error Benchmark",
		EnvironmentID:   "01900000-0000-7000-8000-000000000512",
		EnvironmentName: "benchmark",
	}
	if scopeError := database.EnsureIngestionScope(context.Background(), ingestion); scopeError != nil {
		b.Fatal(scopeError)
	}
	b.Cleanup(func() { pgtest.CleanupScope(b, database, ingestion.ProjectID) })

	startedAt := time.Now().UTC().Add(-time.Hour)
	b.ResetTimer()
	for iteration := 0; iteration < b.N; iteration++ {
		events := make([]telemetry.Event, batchSize)
		for index := range events {
			timestamp := startedAt.Add(time.Duration(iteration*batchSize+index) * time.Millisecond)
			spanID := fmt.Sprintf("%016x", iteration*batchSize+index+1)
			events[index] = telemetry.Event{
				ID:                 telemetry.DeterministicID(timestamp, "error-benchmark", strconv.Itoa(iteration), strconv.Itoa(index)),
				ProjectID:          ingestion.ProjectID,
				Environment:        ingestion.EnvironmentName,
				ServiceName:        "benchmark-service",
				Type:               telemetry.EventRPC,
				Signal:             telemetry.SignalTrace,
				Timestamp:          timestamp,
				Duration:           time.Millisecond,
				Status:             "ERROR",
				Operation:          "GET /orders/" + strconv.Itoa(index%distinctFailures),
				ErrorMessage:       "order " + strconv.Itoa(index) + " not found",
				TraceID:            hex.EncodeToString([]byte(fmt.Sprintf("%016d", iteration))),
				SpanID:             spanID,
				Attributes:         map[string]any{},
				ResourceAttributes: map[string]any{},
				ScopeAttributes:    map[string]any{},
				RecordAttributes:   map[string]any{},
			}
		}
		if storeError := database.RecordFailures(context.Background(), ingestion, events); storeError != nil {
			b.Fatal(storeError)
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(batchSize*b.N)/b.Elapsed().Seconds(), "records/s")
}
