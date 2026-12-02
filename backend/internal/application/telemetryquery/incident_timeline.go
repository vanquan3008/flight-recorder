package telemetryquery

import (
	"context"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/incident"
)

// ListIncidentOccurrences pages an incident's occurrences, newest first, from PostgreSQL and
// fills each with its failing span or log from ClickHouse. An occurrence whose telemetry has
// expired, or that never had any (a detector finding), keeps only the fields every occurrence of
// the incident shares: service, error type and HTTP status.
func (service *Service) ListIncidentOccurrences(ctx context.Context, project, environment, incidentID string, limit int, before time.Time, beforeID string) ([]incident.Occurrence, error) {
	occurrences, err := service.incidents.ListIncidentOccurrenceLinks(ctx, project, environment, incidentID, limit, before, beforeID)
	if err != nil || len(occurrences) == 0 {
		return occurrences, err
	}
	references := make([]eventReference, len(occurrences))
	for index, occurrence := range occurrences {
		references[index] = eventReference{id: occurrence.EventID, at: occurrence.OccurredAt}
	}
	details, err := service.failureDetails(ctx, project, environment, references)
	if err != nil {
		return nil, err
	}
	for index, occurrence := range occurrences {
		if event, found := details[occurrence.EventID]; found {
			occurrences[index] = incident.Occurrence{
				ID: occurrence.ID, EventID: occurrence.EventID, OccurredAt: occurrence.OccurredAt,
				ServiceName: event.ServiceName, TraceID: event.TraceID, EventType: event.EventType,
				Operation: event.Operation, ErrorType: event.ErrorType, ErrorMessage: event.ErrorMessage,
				HTTPStatus: event.HTTPStatus,
			}
		}
	}
	return occurrences, nil
}

// ListIncidentEvents pages an incident's events, oldest first, filled the same way as
// ListIncidentOccurrences.
func (service *Service) ListIncidentEvents(ctx context.Context, project, environment, incidentID string, limit int, after time.Time, afterID string) ([]incident.Event, error) {
	events, err := service.incidents.ListIncidentEventLinks(ctx, project, environment, incidentID, limit, after, afterID)
	if err != nil || len(events) == 0 {
		return events, err
	}
	references := make([]eventReference, len(events))
	for index, event := range events {
		references[index] = eventReference{id: event.EventID, at: event.OccurredAt}
	}
	details, err := service.failureDetails(ctx, project, environment, references)
	if err != nil {
		return nil, err
	}
	for index, event := range events {
		if detail, found := details[event.EventID]; found {
			// The link's timestamp is the page cursor; keep it even if ClickHouse rounds it.
			detail.OccurredAt = event.OccurredAt
			events[index] = detail
		}
	}
	return events, nil
}

type eventReference struct {
	id string
	at time.Time
}

// failureDetails reads, in one query, the failures of the references still within the project's
// retention. A page spans a bounded time range, which selects few ClickHouse granules.
func (service *Service) failureDetails(ctx context.Context, project, environment string, references []eventReference) (map[string]incident.Event, error) {
	cutoff, err := service.retention.Cutoff(ctx, project)
	if err != nil {
		return nil, err
	}
	ids, from, to := retainedRange(references, cutoff)
	if len(ids) == 0 {
		return nil, nil
	}
	events, err := service.failures.FailureEvents(ctx, project, environment, ids, from, to)
	if err != nil {
		return nil, err
	}
	details := make(map[string]incident.Event, len(events))
	for _, event := range events {
		details[event.EventID] = event
	}
	return details, nil
}

// linkPrecision is how finely PostgreSQL stores a link's time. ClickHouse keeps the event's
// nanoseconds, so the event can be up to this much later than its link.
const linkPrecision = time.Microsecond

// retainedRange returns the IDs that occurred at or after cutoff and the time range their events
// lie in. A zero cutoff keeps every reference.
func retainedRange(references []eventReference, cutoff time.Time) (ids []string, from, to time.Time) {
	for _, reference := range references {
		if reference.at.Before(cutoff) {
			continue
		}
		if len(ids) == 0 || reference.at.Before(from) {
			from = reference.at
		}
		if len(ids) == 0 || reference.at.After(to) {
			to = reference.at
		}
		ids = append(ids, reference.id)
	}
	if len(ids) == 0 {
		return nil, time.Time{}, time.Time{}
	}
	return ids, from, to.Add(linkPrecision)
}
