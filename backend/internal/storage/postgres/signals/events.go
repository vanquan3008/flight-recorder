package signals

import (
	"cmp"
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/incidents"
)

// RecordFailures links the failing spans and logs of a batch to their incidents, opening or
// reopening incidents as needed, in one transaction. Other events are skipped. The events
// themselves live in ClickHouse, which the caller writes first. The ingestion pipeline
// acknowledges only after this returns. Errors caused by event content wrap
// telemetry.ErrInvalidEvent.
func (store *SignalStore) RecordFailures(ctx context.Context, ingestion config.IngestionConfig, events []telemetry.Event) error {
	var failures []telemetry.Event
	for _, event := range events {
		if event.ProjectID != ingestion.ProjectID || event.Environment != ingestion.EnvironmentName {
			return errors.New("event ingestion scope mismatch")
		}
		if incident.Candidate(event) {
			failures = append(failures, event)
		}
	}
	if len(failures) == 0 {
		return nil
	}
	// Replicas can receive the same batch in different orders. Acquire row locks in a stable order.
	slices.SortStableFunc(failures, func(left, right telemetry.Event) int {
		return cmp.Or(cmp.Compare(left.ID, right.ID), left.Timestamp.Compare(right.Timestamp))
	})
	return markInvalidEvents(pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		return incidents.RecordOccurrences(ctx, transaction, ingestion, failures)
	}))
}
