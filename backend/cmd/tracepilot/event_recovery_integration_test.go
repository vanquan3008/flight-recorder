package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/clickhouse/integration/chtest"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// Inject a lost response at one storage boundary. All writes before it are real.
type interruptedWrite struct {
	eventTelemetry
	incidentRecorder
	at string
}

var errInterruptedWrite = errors.New("injected interruption")

func (w interruptedWrite) StoreFailures(ctx context.Context, project, environment string, batch []telemetry.Event) error {
	if w.at == "after raw" {
		return errInterruptedWrite
	}
	if err := w.eventTelemetry.StoreFailures(ctx, project, environment, batch); err != nil {
		return err
	}
	if w.at == "after failures" {
		return errInterruptedWrite
	}
	return nil
}

func (w interruptedWrite) RecordFailures(ctx context.Context, scope config.IngestionConfig, batch []telemetry.Event) error {
	if w.at == "before postgres" {
		return errInterruptedWrite
	}
	if err := w.incidentRecorder.RecordFailures(ctx, scope, batch); err != nil {
		return err
	}
	return errInterruptedWrite // committed, but ACK lost
}

func TestRetryConvergesAcrossStorageBoundariesIntegration(t *testing.T) {
	ch := chtest.New(t)
	ctx := context.Background()
	for i, stage := range []string{"after raw", "after failures", "before postgres", "after postgres"} {
		t.Run(stage, func(t *testing.T) {
			pg, scope := pgtest.NewScope(t)
			pgtest.CreateWebhook(t, pg, scope, "test")
			at := time.Now().UTC().Truncate(time.Microsecond)
			event := pgtest.FailingSpan(scope, at, fmt.Sprintf("%016x", i+1), stage)
			event.EnvironmentID = scope.EnvironmentID
			batch := []telemetry.Event{event}
			fault := interruptedWrite{ch, pg, stage}
			first := eventWriter{telemetry: fault, incidents: fault}
			if err := first.StoreEvents(ctx, scope, batch); !errors.Is(err, errInterruptedWrite) {
				t.Fatalf("unexpected first write: %v", err)
			}
			check := func(failures int64, links int) {
				t.Helper()
				where := " FINAL WHERE event_id = '" + event.ID + "'"
				if got := ch.Count(t, "SELECT count() FROM tracepilot_spans"+where); got != 1 {
					t.Fatalf("raw rows = %d", got)
				}
				if got := ch.Count(t, "SELECT count() FROM tracepilot_failure_events"+where); got != failures {
					t.Fatalf("failure rows = %d, want %d", got, failures)
				}
				got := pgtest.CountRows(t, pg, "SELECT count(*) FROM incident_occurrences WHERE project_id=$1 AND event_id=$2", scope.ProjectID, event.ID)
				if n := pgtest.CountRows(t, pg, "SELECT count(*) FROM webhook_deliveries WHERE project_id=$1", scope.ProjectID); n != links {
					t.Fatalf("deliveries = %d, want %d", n, links)
				}
				if got != links {
					t.Fatalf("links = %d, want %d", got, links)
				}
			}
			switch stage {
			case "after raw":
				check(0, 0)
			case "after postgres":
				check(1, 1)
			default:
				check(1, 0)
			}
			restarted := eventWriter{telemetry: ch, incidents: pg}
			for range 2 {
				if err := restarted.StoreEvents(ctx, scope, batch); err != nil {
					t.Fatal(err)
				}
				check(1, 1)
			}
		})
	}
}
