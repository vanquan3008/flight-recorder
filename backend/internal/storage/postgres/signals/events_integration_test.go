package signals_test

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestRecordFailuresIdempotentIntegration(t *testing.T) {
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	databaseURL := os.Getenv("TRACEPILOT_DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("TRACEPILOT_DATABASE_URL is required")
	}
	database, openError := pgtest.Open(context.Background(), config.DatabaseConfig{
		URL:                   databaseURL,
		MaxConnections:        4,
		MinConnections:        0,
		MaxConnectionLifetime: time.Minute,
		MaxConnectionIdleTime: time.Minute,
		HealthCheckPeriod:     time.Minute,
	})
	if openError != nil {
		t.Fatal(openError)
	}

	ingestion := config.IngestionConfig{
		ProjectID:       "01900000-0000-7000-8000-000000000101",
		ProjectSlug:     "phase2-integration",
		ProjectName:     "Phase 2 Integration",
		EnvironmentID:   "01900000-0000-7000-8000-000000000102",
		EnvironmentName: "test",
	}
	pgtest.EnsureScope(t, database, ingestion)
	t.Cleanup(func() { pgtest.CleanupScope(t, database, ingestion.ProjectID) })
	timestamp := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	event := telemetry.Event{
		ID:                 telemetry.DeterministicID(timestamp, "integration", "event"),
		ProjectID:          ingestion.ProjectID,
		Environment:        ingestion.EnvironmentName,
		ServiceName:        "integration-service",
		Type:               telemetry.EventHTTPServer,
		Timestamp:          timestamp,
		Duration:           time.Millisecond,
		Status:             "ERROR",
		TraceID:            "0123456789abcdef0123456789abcdef",
		SpanID:             "0123456789abcdef",
		Attributes:         map[string]any{"attempt": "same-event"},
		Signal:             telemetry.SignalTrace,
		ResourceAttributes: map[string]any{"service.name": "integration-service"},
		ScopeName:          "integration-test",
		ScopeAttributes:    map[string]any{},
		RecordAttributes:   map[string]any{"attempt": "same-event"},
	}
	// Healthy telemetry lives only in ClickHouse and never reaches PostgreSQL.
	healthy := event
	healthy.ID, healthy.Status = telemetry.DeterministicID(timestamp, "integration", "healthy"), "OK"
	info := event
	info.ID, info.Type, info.Signal, info.Status = telemetry.DeterministicID(timestamp, "integration", "log"), telemetry.EventLog, telemetry.SignalLog, ""
	info.SeverityNumber, info.Severity, info.LogBody = 9, "INFO", map[string]any{"message": "belongs in ClickHouse"}
	for range 2 {
		if storeError := database.RecordFailures(context.Background(), ingestion, []telemetry.Event{event, healthy, info}); storeError != nil {
			t.Fatal(storeError)
		}
	}
	var failing, others int
	if queryError := database.Pool.QueryRow(context.Background(),
		"SELECT count(*) FILTER (WHERE event_id = $2), count(*) FILTER (WHERE event_id <> $2) FROM incident_occurrences WHERE project_id = $1",
		ingestion.ProjectID, event.ID).Scan(&failing, &others); queryError != nil {
		t.Fatal(queryError)
	}
	if failing != 1 || others != 0 {
		t.Fatalf("occurrences: failing=%d others=%d; want one occurrence for the error only", failing, others)
	}
}

func TestRecordFailuresDeduplicatesConcurrentIncidentCandidatesIntegration(t *testing.T) {
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	databaseURL := os.Getenv("TRACEPILOT_DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("TRACEPILOT_DATABASE_URL is required")
	}
	database, openError := pgtest.Open(context.Background(), config.DatabaseConfig{
		URL: databaseURL, MaxConnections: 4, MaxConnectionLifetime: time.Minute, MaxConnectionIdleTime: time.Minute, HealthCheckPeriod: time.Minute,
	})
	if openError != nil {
		t.Fatal(openError)
	}
	t.Cleanup(database.Close)

	runID := time.Now().UTC().Format(time.RFC3339Nano)
	projectID := telemetry.DeterministicID(time.Now().UTC(), "concurrent-incident-project", runID)
	ingestion := config.IngestionConfig{
		ProjectID:       projectID,
		ProjectSlug:     "concurrent-incident-" + projectID[24:32],
		ProjectName:     "Concurrent Incident Integration",
		EnvironmentID:   telemetry.DeterministicID(time.Now().UTC(), "concurrent-incident-environment", runID),
		EnvironmentName: "test",
	}
	pgtest.EnsureScope(t, database, ingestion)
	t.Cleanup(func() { pgtest.CleanupScope(t, database, ingestion.ProjectID) })

	timestamp := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	events := []telemetry.Event{
		{ID: telemetry.DeterministicID(timestamp, "concurrent-incident", "one"), ProjectID: ingestion.ProjectID, Environment: ingestion.EnvironmentName, ServiceName: "checkout", Type: telemetry.EventException, Timestamp: timestamp, Severity: "ERROR", ErrorType: "timeout", ErrorMessage: "upstream timed out", Signal: telemetry.SignalLog, Attributes: map[string]any{}, ResourceAttributes: map[string]any{}, ScopeAttributes: map[string]any{}, RecordAttributes: map[string]any{}},
		{ID: telemetry.DeterministicID(timestamp, "concurrent-incident", "two"), ProjectID: ingestion.ProjectID, Environment: ingestion.EnvironmentName, ServiceName: "checkout", Type: telemetry.EventException, Timestamp: timestamp.Add(time.Second), Severity: "ERROR", ErrorType: "timeout", ErrorMessage: "upstream timed out", Signal: telemetry.SignalLog, Attributes: map[string]any{}, ResourceAttributes: map[string]any{}, ScopeAttributes: map[string]any{}, RecordAttributes: map[string]any{}},
	}
	var group sync.WaitGroup
	errors := make(chan error, len(events))
	for _, event := range events {
		group.Add(1)
		go func(event telemetry.Event) {
			defer group.Done()
			errors <- database.RecordFailures(context.Background(), ingestion, []telemetry.Event{event})
		}(event)
	}
	group.Wait()
	close(errors)
	for storeError := range errors {
		if storeError != nil {
			t.Fatal(storeError)
		}
	}

	var incidents, occurrences int
	if queryError := database.Pool.QueryRow(context.Background(), "SELECT count(*) FROM incidents WHERE project_id = $1", ingestion.ProjectID).Scan(&incidents); queryError != nil {
		t.Fatal(queryError)
	}
	if queryError := database.Pool.QueryRow(context.Background(), "SELECT count(*) FROM incident_occurrences WHERE project_id = $1", ingestion.ProjectID).Scan(&occurrences); queryError != nil {
		t.Fatal(queryError)
	}
	if incidents != 1 || occurrences != 2 {
		t.Fatalf("incidents=%d occurrences=%d, want 1 and 2", incidents, occurrences)
	}
}

func TestRecordFailuresRecoversAfterRolledBackBatchIntegration(t *testing.T) {
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	databaseURL := os.Getenv("TRACEPILOT_DATABASE_URL")
	if databaseURL == "" {
		t.Fatal("TRACEPILOT_DATABASE_URL is required")
	}
	database, openError := pgtest.Open(context.Background(), config.DatabaseConfig{
		URL:                   databaseURL,
		MaxConnections:        4,
		MinConnections:        0,
		MaxConnectionLifetime: time.Minute,
		MaxConnectionIdleTime: time.Minute,
		HealthCheckPeriod:     time.Minute,
	})
	if openError != nil {
		t.Fatal(openError)
	}
	ingestion := config.IngestionConfig{
		ProjectID:       "01900000-0000-7000-8000-000000000201",
		ProjectSlug:     "rollback-integration",
		ProjectName:     "Rollback Integration",
		EnvironmentID:   "01900000-0000-7000-8000-000000000202",
		EnvironmentName: "test",
	}
	pgtest.EnsureScope(t, database, ingestion)
	t.Cleanup(func() { pgtest.CleanupScope(t, database, ingestion.ProjectID) })
	timestamp := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	badEvent := telemetry.Event{
		ID:          telemetry.DeterministicID(timestamp, "rollback", "bad"),
		ProjectID:   ingestion.ProjectID,
		Environment: ingestion.EnvironmentName,
		ServiceName: "rollback-service",
		Type:        telemetry.EventLog,
		Signal:      telemetry.SignalLog,
		Severity:    "ERROR",
		Timestamp:   timestamp,
		Attributes:  map[string]any{},
	}
	badEvent.ID = "not-a-uuid"
	if storeError := database.RecordFailures(context.Background(), ingestion, []telemetry.Event{badEvent}); storeError == nil {
		t.Fatal("expected invalid event ID to roll back the transaction")
	}
	goodEvent := badEvent
	goodEvent.ID = telemetry.DeterministicID(timestamp, "rollback", "good")
	if storeError := database.RecordFailures(context.Background(), ingestion, []telemetry.Event{goodEvent}); storeError != nil {
		t.Fatalf("retry after rollback failed: %v", storeError)
	}
	var count int
	if queryError := database.Pool.QueryRow(context.Background(), "SELECT count(*) FROM incident_occurrences WHERE project_id = $1 AND event_id = $2", ingestion.ProjectID, goodEvent.ID).Scan(&count); queryError != nil {
		t.Fatal(queryError)
	}
	if count != 1 {
		t.Fatalf("retried event count = %d", count)
	}
}
