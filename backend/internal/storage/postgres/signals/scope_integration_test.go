package signals_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestSameSpanInTwoEnvironmentsIntegration(t *testing.T) {
	database := pgtest.OpenDatabase(t)
	projectID := "01900000-0000-7000-8000-000000000811"
	environments := []config.IngestionConfig{
		{ProjectID: projectID, ProjectSlug: "span-scope", ProjectName: "Span Scope", EnvironmentID: "01900000-0000-7000-8000-000000000812", EnvironmentName: "staging"},
		{ProjectID: projectID, ProjectSlug: "span-scope", ProjectName: "Span Scope", EnvironmentID: "01900000-0000-7000-8000-000000000813", EnvironmentName: "production"},
	}
	t.Cleanup(func() { pgtest.CleanupScope(t, database, projectID) })
	startedAt := time.Date(2026, 8, 14, 12, 0, 0, 0, time.UTC)
	for _, ingestion := range environments {
		pgtest.EnsureScope(t, database, ingestion)
		event := telemetry.Event{
			ID:                 telemetry.DeterministicID(startedAt, ingestion.ProjectID, ingestion.EnvironmentID, "trace-1", "span-1"),
			ProjectID:          ingestion.ProjectID,
			Environment:        ingestion.EnvironmentName,
			ServiceName:        "checkout",
			TraceID:            "0123456789abcdef0123456789abcdef",
			SpanID:             "0123456789abcdef",
			Type:               telemetry.EventCustom,
			Timestamp:          startedAt,
			Duration:           time.Millisecond,
			Status:             "ERROR",
			Operation:          "POST /checkout",
			Attributes:         map[string]any{},
			Signal:             telemetry.SignalTrace,
			ResourceAttributes: map[string]any{},
			ScopeAttributes:    map[string]any{},
			RecordAttributes:   map[string]any{},
			SpanEvents:         []telemetry.SpanEvent{},
			SpanLinks:          []telemetry.SpanLink{},
		}
		if storeError := database.RecordFailures(context.Background(), ingestion, []telemetry.Event{event}); storeError != nil {
			t.Fatalf("store span in %s: %v", ingestion.EnvironmentName, storeError)
		}
	}
	var stored int
	if countError := database.Pool.QueryRow(context.Background(), "SELECT count(*) FROM incident_occurrences WHERE project_id = $1", projectID).Scan(&stored); countError != nil {
		t.Fatal(countError)
	}
	if stored != 2 {
		t.Fatalf("occurrences stored across two environments = %d, want 2", stored)
	}
}
