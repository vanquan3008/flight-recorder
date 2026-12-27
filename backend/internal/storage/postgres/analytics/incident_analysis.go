package analytics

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
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/incidents"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

const (
	observabilityOperation = "observability baseline"
	observabilityMessage   = "Telemetry deviated from its baseline"
)

// PersistObservabilityIncident atomically stores the detector's occurrence, incident, evidence
// and outbox entry for one service.
func (store *AnalyticsStore) PersistObservabilityIncident(ctx context.Context, ingestion config.IngestionConfig, service string, end time.Time, evidence []analysis.Evidence) error {
	event := telemetry.Event{
		ID:        telemetry.DeterministicID(end, "observability-detection", ingestion.ProjectID, ingestion.EnvironmentID, service),
		ProjectID: ingestion.ProjectID, Environment: ingestion.EnvironmentName,
		ServiceName: service, Type: telemetry.EventCustom, Timestamp: end, Severity: "ERROR", Status: "ERROR",
		Operation: observabilityOperation, ErrorType: incident.BaselineErrorType, ErrorMessage: observabilityMessage,
		Attributes: map[string]any{"detector": "baseline"},
	}
	err := pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		_, recordError := incidents.RecordDetection(ctx, transaction, ingestion, event, evidence)
		return recordError
	})
	if err != nil {
		return fmt.Errorf("persist observability incident: %w", err)
	}
	return nil
}

// IncidentEvidence returns an incident's primary service and latest evidence.
// found is false for a missing incident.
func (store *AnalyticsStore) IncidentEvidence(ctx context.Context, projectID, environmentID, incidentID string) (service string, evidence []analysis.Evidence, found bool, err error) {
	service, err = store.queries.GetIncidentPrimaryService(ctx, sqlcstore.GetIncidentPrimaryServiceParams{ProjectID: projectID, EnvironmentID: environmentID, ID: incidentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, false, nil
	}
	if err != nil {
		return "", nil, false, fmt.Errorf("load incident for analysis: %w", err)
	}
	rows, err := store.queries.ListLatestIncidentEvidence(ctx, sqlcstore.ListLatestIncidentEvidenceParams{ProjectID: projectID, EnvironmentID: environmentID, IncidentID: incidentID})
	if err != nil {
		return "", nil, false, fmt.Errorf("list incident evidence: %w", err)
	}
	evidence = make([]analysis.Evidence, 0, len(rows))
	for _, row := range rows {
		evidence = append(evidence, analysis.Evidence{
			ID: row.ID, SeriesID: row.SeriesID, SignalType: row.SignalType, EntityType: row.EntityType,
			EntityID: row.EntityID, MetricName: row.MetricName, Direction: row.Direction,
			ObservedValue: row.ObservedValue, BaselineValue: row.BaselineValue, ChangeRatio: row.ChangeRatio,
			WindowStartedAt: row.WindowStartedAt, WindowEndedAt: row.WindowEndedAt,
			TraceIDs: row.TraceIDs, Summary: row.Summary,
		})
	}
	return service, evidence, true, nil
}
