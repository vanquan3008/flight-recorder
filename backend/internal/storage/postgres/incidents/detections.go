package incidents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/outbox"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgbatch"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// RecordDetection stores what a detector found: the occurrence, its incident, the evidence and,
// when the incident opens or reopens, the webhook. The detector's event exists only as that
// occurrence; its fields are the incident's own, which timelines show for it. Recording the same
// event again returns the incident it already belongs to.
func RecordDetection(ctx context.Context, transaction pgx.Tx, ingestion config.IngestionConfig, event telemetry.Event, evidence []analysis.Evidence) (string, error) {
	queries := sqlcstore.New(transaction)
	incidentID, reopenID, created, err := RecordOccurrence(ctx, transaction, ingestion, event)
	if err != nil {
		return "", err
	}
	if incidentID == "" {
		incidentID, err = queries.GetOccurrenceIncidentID(ctx, sqlcstore.GetOccurrenceIncidentIDParams{ProjectID: ingestion.ProjectID, EventID: event.ID})
		if err != nil {
			return "", fmt.Errorf("find recorded incident: %w", err)
		}
	}
	queue := &pgbatch.Queue{}
	writes := sqlcstore.New(queue)
	for _, item := range evidence {
		traceIDs := item.TraceIDs
		if traceIDs == nil {
			traceIDs = []string{} // the column is NOT NULL
		}
		writes.InsertDetectedEvidence(ctx, sqlcstore.InsertDetectedEvidenceParams{
			ID:        telemetry.DeterministicID(event.Timestamp, "incident-evidence", incidentID, item.SignalType, item.EntityID, item.MetricName, item.SeriesID),
			ProjectID: ingestion.ProjectID, EnvironmentID: ingestion.EnvironmentID, IncidentID: incidentID,
			SignalType: item.SignalType, EntityType: item.EntityType, EntityID: item.EntityID,
			MetricName: item.MetricName, Direction: item.Direction, ObservedValue: item.ObservedValue,
			BaselineValue: item.BaselineValue, ChangeRatio: item.ChangeRatio,
			WindowStartedAt: item.WindowStartedAt, WindowEndedAt: item.WindowEndedAt,
			TraceIDs: traceIDs, Summary: item.Summary, SeriesID: item.SeriesID,
		})
	}
	if err := queue.Send(ctx, transaction); err != nil {
		return "", fmt.Errorf("insert incident evidence: %w", err)
	}
	if !created && reopenID == "" {
		return incidentID, nil
	}
	return incidentID, EnqueueIncidentOpened(ctx, transaction, ingestion.ProjectID, ingestion.EnvironmentID,
		incidentID, event.ServiceName, incident.Title(event), incident.Severity(event), reopenID)
}

// ResolveRecovered resolves an incident whose alert ended and queues the webhook. It changes only an
// OPEN incident: once someone investigates, ignores or resolves it, the status is theirs.
func ResolveRecovered(ctx context.Context, transaction pgx.Tx, projectID, environmentID, incidentID string) error {
	queries := sqlcstore.New(transaction)
	previous, err := queries.LockIncidentStatus(ctx, sqlcstore.LockIncidentStatusParams{ProjectID: projectID, EnvironmentID: environmentID, ID: incidentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // Retention removed it.
	}
	if err != nil {
		return fmt.Errorf("load incident status: %w", err)
	}
	if previous != "OPEN" {
		return nil
	}
	const status = "RESOLVED"
	changedAt := time.Now().UTC()
	if err := queries.SetIncidentStatus(ctx, sqlcstore.SetIncidentStatusParams{
		ProjectID: projectID, EnvironmentID: environmentID, ID: incidentID, Status: status, ChangedAt: changedAt,
	}); err != nil {
		return fmt.Errorf("set incident status: %w", err)
	}
	changeID := telemetry.DeterministicID(changedAt, "incident-recovered", projectID, incidentID)
	if err := queries.InsertIncidentStatusChange(ctx, sqlcstore.InsertIncidentStatusChangeParams{
		ID: changeID, ProjectID: projectID, IncidentID: incidentID, PreviousStatus: previous, Status: status, ChangedAt: changedAt,
	}); err != nil {
		return fmt.Errorf("record incident status change: %w", err)
	}
	return outbox.EnqueueDeliveries(ctx, transaction, projectID, statusEvents[status], changeID, incidentStatusPayload{
		IncidentID: incidentID, EnvironmentID: environmentID, PreviousStatus: previous, Status: status,
	})
}
