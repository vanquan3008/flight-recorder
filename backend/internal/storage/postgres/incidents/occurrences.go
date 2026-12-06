package incidents

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgbatch"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

const incidentDeduplicationWindow = time.Hour

// incidentOccurrences collects the new occurrences one batch adds to a single
// incident, so the incident row is written once instead of once per event.
type incidentOccurrences struct {
	id               string
	created          bool
	reopened         bool   // a RESOLVED incident that failed again after it was resolved
	reopenID         string // the status change that recorded the reopen
	lastSeenAt       time.Time
	storedLastSeenAt time.Time         // watermark before this batch; late details cannot replace newer ones
	events           []telemetry.Event // oldest first
}

// fingerprintGroup is the not yet recorded events of one fingerprint, oldest first, and the
// incidents they attach to.
type fingerprintGroup struct {
	fingerprint string
	issueID     string
	fresh       []telemetry.Event
	touched     []*incidentOccurrences
}

// RecordOccurrences batches failing events by sorted fingerprint locks to prevent deadlocks.
func RecordOccurrences(ctx context.Context, transaction pgx.Tx, ingestion config.IngestionConfig, events []telemetry.Event) error {
	candidates := make([]telemetry.Event, 0, len(events))
	for _, event := range events {
		if incident.Candidate(event) {
			candidates = append(candidates, event)
		}
	}
	touched, storeError := storeOccurrences(ctx, transaction, ingestion, candidates)
	if storeError != nil {
		return storeError
	}
	for _, record := range touched {
		if !record.created && !record.reopened {
			continue
		}
		opening := record.events[0]
		if enqueueError := EnqueueIncidentOpened(
			ctx, transaction, ingestion.ProjectID, ingestion.EnvironmentID,
			record.id, opening.ServiceName, incident.Title(opening), incident.Severity(opening), record.reopenID,
		); enqueueError != nil {
			return enqueueError
		}
	}
	return nil
}

// RecordOccurrence records a single event and returns its incident and optional reopen status.
func RecordOccurrence(ctx context.Context, transaction pgx.Tx, ingestion config.IngestionConfig, event telemetry.Event) (incidentID, reopenID string, created bool, err error) {
	touched, storeError := storeOccurrences(ctx, transaction, ingestion, []telemetry.Event{event})
	if storeError != nil || len(touched) == 0 {
		return "", "", false, storeError
	}
	return touched[0].id, touched[0].reopenID, touched[0].created, nil
}

func storeOccurrences(ctx context.Context, transaction pgx.Tx, ingestion config.IngestionConfig, events []telemetry.Event) ([]*incidentOccurrences, error) {
	if len(events) == 0 {
		return nil, nil
	}
	// 1. Group events by fingerprint and acquire sorted advisory locks
	queries := sqlcstore.New(transaction)
	byFingerprint := make(map[string][]telemetry.Event)
	for _, event := range events {
		fingerprint := incident.Fingerprint(event)
		byFingerprint[fingerprint] = append(byFingerprint[fingerprint], event)
	}
	fingerprints := slices.Sorted(maps.Keys(byFingerprint))
	lockKeys := make([]string, len(fingerprints))
	for index, fingerprint := range fingerprints {
		lockKeys[index] = ingestion.ProjectID + ":" + ingestion.EnvironmentID + ":" + fingerprint
	}
	if lockError := queries.LockIncidentFingerprints(ctx, lockKeys); lockError != nil {
		return nil, fmt.Errorf("lock incident fingerprints: %w", lockError)
	}

	// 2. Filter out already-recorded occurrences
	recorded, recordedError := recordedEventIDs(ctx, queries, ingestion.ProjectID, events)
	if recordedError != nil {
		return nil, recordedError
	}
	var groups []*fingerprintGroup
	for _, fingerprint := range fingerprints {
		if fresh := unrecordedEvents(byFingerprint[fingerprint], recorded); len(fresh) > 0 {
			groups = append(groups, &fingerprintGroup{fingerprint: fingerprint, fresh: fresh})
		}
	}
	if len(groups) == 0 {
		return nil, nil
	}
	if issueError := upsertIssues(ctx, queries, ingestion, groups); issueError != nil {
		return nil, issueError
	}

	// 3. Look up matching active incidents and attach events
	existing, findError := findIncidents(ctx, queries, ingestion, groups)
	if findError != nil {
		return nil, findError
	}
	probe := 0
	for _, group := range groups {
		attachEvents(ingestion, group, existing[probe:probe+len(group.fresh)])
		probe += len(group.fresh)
	}

	// 4. Reopen any resolved incidents and flush writes in one batch
	queue := &pgbatch.Queue{}
	writes := sqlcstore.New(queue)
	if reopenError := reopenResolved(ctx, queries, writes, ingestion, groups); reopenError != nil {
		return nil, reopenError
	}
	var touched []*incidentOccurrences
	for _, group := range groups {
		for _, record := range group.touched {
			queueIncidentWrite(ctx, writes, ingestion, group, record)
		}
		touched = append(touched, group.touched...)
	}
	if sendError := queue.Send(ctx, transaction); sendError != nil {
		return nil, fmt.Errorf("write incident occurrences: %w", sendError)
	}
	return touched, nil
}

func attachEvents(ingestion config.IngestionConfig, group *fingerprintGroup, existing []*incidentOccurrences) {
	byID := make(map[string]*incidentOccurrences)
	for index, event := range group.fresh {
		target := latestWithinWindow(group.touched, event.Timestamp)
		if target == nil {
			found := existing[index]
			if found == nil {
				found = &incidentOccurrences{
					id:         telemetry.DeterministicID(event.Timestamp, "incident", ingestion.ProjectID, ingestion.EnvironmentID, group.fingerprint, event.ID),
					created:    true,
					lastSeenAt: event.Timestamp,
				}
			}
			if known, exists := byID[found.id]; exists {
				found = known
			} else {
				byID[found.id] = found
				group.touched = append(group.touched, found)
			}
			target = found
		}
		target.events = append(target.events, event)
		if event.Timestamp.After(target.lastSeenAt) {
			target.lastSeenAt = event.Timestamp
		}
	}
}

// recordedEventIDs returns the events a previous attempt already recorded.
func recordedEventIDs(ctx context.Context, queries *sqlcstore.Queries, projectID string, events []telemetry.Event) (map[string]bool, error) {
	ids := make(map[string]bool, len(events))
	for _, event := range events {
		ids[event.ID] = true
	}
	recorded, queryError := queries.ListRecordedOccurrenceEventIDs(ctx, sqlcstore.ListRecordedOccurrenceEventIDsParams{
		ProjectID: projectID, EventIDs: slices.Collect(maps.Keys(ids)),
	})
	if queryError != nil {
		return nil, fmt.Errorf("check incident occurrences: %w", queryError)
	}
	found := make(map[string]bool, len(recorded))
	for _, eventID := range recorded {
		found[eventID] = true
	}
	return found, nil
}

// unrecordedEvents drops duplicates and recorded events, and returns the rest oldest first.
func unrecordedEvents(events []telemetry.Event, recorded map[string]bool) []telemetry.Event {
	unique := make(map[string]telemetry.Event, len(events))
	for _, event := range events {
		if !recorded[event.ID] {
			unique[event.ID] = event
		}
	}
	fresh := slices.Collect(maps.Values(unique))
	slices.SortFunc(fresh, func(first, second telemetry.Event) int {
		if order := first.Timestamp.Compare(second.Timestamp); order != 0 {
			return order
		}
		return strings.Compare(first.ID, second.ID)
	})
	return fresh
}

// latestWithinWindow mirrors findIncidents for incidents this batch already
// touched, whose last_seen_at in the database is not updated yet.
func latestWithinWindow(touched []*incidentOccurrences, at time.Time) *incidentOccurrences {
	var latest *incidentOccurrences
	for _, record := range touched {
		if record.lastSeenAt.Before(at.Add(-incidentDeduplicationWindow)) || record.lastSeenAt.After(at.Add(incidentDeduplicationWindow)) {
			continue
		}
		if latest == nil || record.lastSeenAt.After(latest.lastSeenAt) {
			latest = record
		}
	}
	return latest
}

// findIncidents looks up, in one query, the incident each fresh event's window holds in the
// database, in group order; an entry is nil when there is none.
func findIncidents(ctx context.Context, queries *sqlcstore.Queries, ingestion config.IngestionConfig, groups []*fingerprintGroup) ([]*incidentOccurrences, error) {
	var parameters sqlcstore.FindIncidentsInWindowsParams
	parameters.ProjectID, parameters.EnvironmentID = ingestion.ProjectID, ingestion.EnvironmentID
	for _, group := range groups {
		for _, event := range group.fresh {
			parameters.Fingerprints = append(parameters.Fingerprints, group.fingerprint)
			parameters.WindowStarts = append(parameters.WindowStarts, event.Timestamp.Add(-incidentDeduplicationWindow))
			parameters.WindowEnds = append(parameters.WindowEnds, event.Timestamp.Add(incidentDeduplicationWindow))
		}
	}
	rows, queryError := queries.FindIncidentsInWindows(ctx, parameters)
	if queryError != nil {
		return nil, fmt.Errorf("find incidents: %w", queryError)
	}
	found := make([]*incidentOccurrences, len(parameters.Fingerprints))
	for _, row := range rows {
		// Positions count from one, as SQL arrays do.
		found[row.Position-1] = &incidentOccurrences{id: row.ID, lastSeenAt: row.LastSeenAt, storedLastSeenAt: row.LastSeenAt}
	}
	return found, nil
}

// reopenResolved reopens RESOLVED incidents extended by a newer failure (without actor).
func reopenResolved(ctx context.Context, queries, writes *sqlcstore.Queries, ingestion config.IngestionConfig, groups []*fingerprintGroup) error {
	reopenedAt := time.Now().UTC()
	parameters := sqlcstore.ReopenResolvedIncidentsParams{ProjectID: ingestion.ProjectID, ReopenedAt: reopenedAt}
	byID := make(map[string]*incidentOccurrences)
	for _, group := range groups {
		for _, record := range group.touched {
			if record.created {
				continue
			}
			byID[record.id] = record
			parameters.IncidentIds = append(parameters.IncidentIds, record.id)
			parameters.LatestEventAts = append(parameters.LatestEventAts, record.events[len(record.events)-1].Timestamp)
		}
	}
	if len(parameters.IncidentIds) == 0 {
		return nil
	}
	reopened, reopenError := queries.ReopenResolvedIncidents(ctx, parameters)
	if reopenError != nil {
		return fmt.Errorf("reopen incidents: %w", reopenError)
	}
	for _, id := range reopened {
		record := byID[id]
		latest := record.events[len(record.events)-1]
		record.reopened = true
		record.reopenID = telemetry.DeterministicID(reopenedAt, "incident-reopen", ingestion.ProjectID, record.id, latest.ID)
		writes.InsertIncidentStatusChange(ctx, sqlcstore.InsertIncidentStatusChangeParams{
			ID:        record.reopenID,
			ProjectID: ingestion.ProjectID, IncidentID: record.id, PreviousStatus: "RESOLVED", Status: "OPEN", ChangedAt: reopenedAt,
		})
	}
	return nil
}
