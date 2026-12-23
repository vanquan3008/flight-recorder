package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres"
)

func TestTwoProjectsKeepTheirTelemetryApartIntegration(t *testing.T) {
	if os.Getenv("TRACEPILOT_INTEGRATION_TEST") != "1" {
		t.Skip("set TRACEPILOT_INTEGRATION_TEST=1 against a migrated disposable PostgreSQL database")
	}
	url := os.Getenv("TRACEPILOT_DATABASE_URL")
	if url == "" {
		t.Fatal("TRACEPILOT_DATABASE_URL is required")
	}
	ctx := context.Background()
	database, openError := postgres.Open(ctx, config.DatabaseConfig{URL: url, MaxConnections: 4, MaxConnectionLifetime: time.Minute, MaxConnectionIdleTime: time.Minute, HealthCheckPeriod: time.Minute})
	if openError != nil {
		t.Fatal(openError)
	}
	t.Cleanup(database.Close)

	run := strings.ToLower(time.Now().UTC().Format("150405.000000000"))
	run = strings.ReplaceAll(run, ".", "")
	base := config.IngestionConfig{
		ProjectID: telemetry.DeterministicID(time.Now(), "scope-base", run), ProjectSlug: "scope-base-" + run, ProjectName: "Scope base",
		EnvironmentID: telemetry.DeterministicID(time.Now(), "scope-base-env", run), EnvironmentName: "test", ScrubFreeText: true,
	}
	if err := database.EnsureIngestionScope(ctx, base); err != nil {
		t.Fatal(err)
	}
	actor := auth.Actor{}
	one, _, oneError := database.CreateProject(ctx, auth.CreateProjectParams{Slug: "scope-one-" + run, Name: "One"}, "", 0, actor)
	two, _, twoError := database.CreateProject(ctx, auth.CreateProjectParams{Slug: "scope-two-" + run, Name: "Two", EnvironmentName: "staging"}, "", 0, actor)
	if oneError != nil || twoError != nil {
		t.Fatal(oneError, twoError)
	}
	cleanup, poolError := pgxpool.New(ctx, url)
	if poolError != nil {
		t.Fatal(poolError)
	}
	t.Cleanup(func() {
		defer cleanup.Close()
		// Incidents and issues reference the project without a cascading foreign key, so they are cleared first.
		for _, id := range []string{one.ID, two.ID, base.ProjectID} {
			for _, table := range []string{"incidents", "issues"} {
				if _, err := cleanup.Exec(ctx, "DELETE FROM "+table+" WHERE project_id = $1", id); err != nil {
					t.Error(err)
				}
			}
			if _, err := cleanup.Exec(ctx, "DELETE FROM projects WHERE id = $1", id); err != nil {
				t.Error(err)
			}
		}
	})

	catalog := newScopeCatalog(base, database)
	store := storeEventsByScope(catalog, database.RecordFailures)
	at := time.Now().UTC().Truncate(time.Second)
	span := func(project auth.Project, environment, service, spanID string) telemetry.Event {
		return telemetry.Event{
			ID: telemetry.DeterministicID(at, "scope-span", project.ID, spanID), ProjectID: project.ID, Environment: environment, ServiceName: service,
			Type: telemetry.EventRPC, Signal: telemetry.SignalTrace, Timestamp: at, Duration: 5 * time.Millisecond, Status: "ERROR", Operation: "work",
			SpanKind: 2, TraceID: strings.Repeat(spanID, 16), SpanID: strings.Repeat(spanID, 8),
			Attributes: map[string]any{}, ResourceAttributes: map[string]any{}, ScopeAttributes: map[string]any{}, RecordAttributes: map[string]any{},
		}
	}
	// One batch mixes both projects, as the shared pipeline's batches do.
	if err := store(ctx, []telemetry.Event{span(one, "production", "checkout", "a"), span(two, "staging", "billing", "b")}); err != nil {
		t.Fatal(err)
	}

	for project, want := range map[auth.Project]string{one: "checkout", two: "billing"} {
		scope, err := catalog.Resolve(ctx, project.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		incidents, err := database.ListIncidents(ctx, project.ID, incident.Filter{EnvironmentID: scope.EnvironmentID, Limit: 10})
		if err != nil || len(incidents) != 1 || incidents[0].PrimaryService != want {
			t.Fatalf("project %s: incidents %+v, error %v; want exactly its own %q incident", project.Slug, incidents, err, want)
		}
	}
	all, err := catalog.All(ctx)
	found := 0
	for _, scope := range all {
		if scope.ProjectID == one.ID || scope.ProjectID == two.ID {
			found++
		}
	}
	if err != nil || found != 2 {
		t.Fatalf("detection must see both new projects, found %d (error %v)", found, err)
	}
}
