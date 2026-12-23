package main

import (
	"context"

	applicationlogs "github.com/vanquan3008/tracepilot/internal/application/logs"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

type eventTelemetry interface {
	StoreLogs(context.Context, string, string, []telemetry.Event) error
	StoreSpans(context.Context, string, string, []telemetry.Event) error
	StoreFailures(context.Context, string, string, []telemetry.Event) error
}

type incidentRecorder interface {
	RecordFailures(context.Context, config.IngestionConfig, []telemetry.Event) error
}

// eventWriter stores logs and spans in ClickHouse, each followed by its failures, and only after
// both succeed links the failures to incidents in PostgreSQL, so a timeline never links an event
// that ClickHouse has not received. Logs and spans are written concurrently, so a batch holds at
// most two ClickHouse connections.
type eventWriter struct {
	telemetry  eventTelemetry
	incidents  incidentRecorder
	writeSlots chan struct{}
}

func (writer eventWriter) StoreEvents(ctx context.Context, scope config.IngestionConfig, events []telemetry.Event) error {
	return applicationlogs.Persist(ctx, events,
		func(ctx context.Context, logs []telemetry.Event) error {
			return writer.storeWithFailures(ctx, scope, logs, writer.telemetry.StoreLogs)
		},
		func(ctx context.Context, spans []telemetry.Event) error {
			return writer.storeWithFailures(ctx, scope, spans, writer.telemetry.StoreSpans)
		},
		func(ctx context.Context, failures []telemetry.Event) error {
			return writer.incidents.RecordFailures(ctx, scope, failures)
		})
}

// storeWithFailures writes one signal's events, then the failing ones among them, on the same
// connection turn rather than in a later round.
func (writer eventWriter) storeWithFailures(ctx context.Context, scope config.IngestionConfig, events []telemetry.Event,
	store func(context.Context, string, string, []telemetry.Event) error) error {
	// All scopes share the ClickHouse budget, including their failure writes.
	if writer.writeSlots != nil {
		select {
		case writer.writeSlots <- struct{}{}:
			defer func() { <-writer.writeSlots }()
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if err := store(ctx, scope.ProjectID, scope.EnvironmentID, events); err != nil {
		return err
	}
	var failures []telemetry.Event
	for _, event := range events {
		if incident.Candidate(event) {
			failures = append(failures, event)
		}
	}
	if len(failures) == 0 {
		return nil
	}
	return writer.telemetry.StoreFailures(ctx, scope.ProjectID, scope.EnvironmentID, failures)
}
