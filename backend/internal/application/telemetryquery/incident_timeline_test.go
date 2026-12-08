package telemetryquery

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/issue"
)

type linkProbe struct {
	incidentReader
	occurrences []incident.Occurrence
	events      []incident.Event
}

func (probe *linkProbe) ListIncidentOccurrenceLinks(context.Context, string, string, string, int, time.Time, string) ([]incident.Occurrence, error) {
	return slices.Clone(probe.occurrences), nil
}

func (probe *linkProbe) ListIncidentEventLinks(context.Context, string, string, string, int, time.Time, string) ([]incident.Event, error) {
	return slices.Clone(probe.events), nil
}

type failureProbe struct {
	stored   []incident.Event
	err      error
	ids      []string
	from, to time.Time
}

func (probe *failureProbe) FailureEvents(_ context.Context, _, _ string, ids []string, from, to time.Time) ([]incident.Event, error) {
	probe.ids, probe.from, probe.to = ids, from, to
	return probe.stored, probe.err
}

func (probe *failureProbe) LatestFailure(_ context.Context, _, _, fingerprint string, from, to time.Time) (issue.Event, bool, error) {
	probe.ids, probe.from, probe.to = []string{fingerprint}, from, to
	return issue.Event{EventID: "latest"}, probe.err == nil, probe.err
}

var timelineCutoff = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

// fresh has its failure in ClickHouse, missing never reached it, and expired is past retention.
func timelineFixture() (*linkProbe, *failureProbe) {
	fresh, missing, expired := timelineCutoff.Add(2*time.Hour), timelineCutoff.Add(time.Hour), timelineCutoff.Add(-time.Hour)
	links := &linkProbe{occurrences: []incident.Occurrence{
		{ID: "o1", EventID: "fresh", OccurredAt: fresh, ServiceName: "incident-service", ErrorType: "IncidentError"},
		{ID: "o2", EventID: "missing", OccurredAt: missing, ServiceName: "incident-service", ErrorType: "IncidentError"},
		{ID: "o3", EventID: "expired", OccurredAt: expired, ServiceName: "incident-service", ErrorType: "IncidentError"},
	}}
	for _, occurrence := range links.occurrences {
		links.events = append(links.events, incident.Event{EventID: occurrence.EventID, OccurredAt: occurrence.OccurredAt,
			ServiceName: occurrence.ServiceName, ErrorType: occurrence.ErrorType})
	}
	status := 503
	failures := &failureProbe{stored: []incident.Event{{EventID: "fresh", OccurredAt: fresh.Add(999 * time.Nanosecond),
		ServiceName: "checkout", TraceID: "trace", EventType: "HTTP_SERVER", Operation: "POST /pay",
		ErrorType: "Timeout", ErrorMessage: "upstream timed out", HTTPStatus: &status}}}
	return links, failures
}

func TestIncidentTimelineFillsRetainedEventsFromClickHouse(t *testing.T) {
	links, failures := timelineFixture()
	service := New(nil, nil, nil, failures, links, &testCutoff{value: timelineCutoff})
	occurrences, err := service.ListIncidentOccurrences(context.Background(), "project", "environment", "incident", 10, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	// Only retained events are looked up, within the range they span. PostgreSQL keeps links to the
	// microsecond, so the range must still cover the stored event's extra nanoseconds.
	stored := failures.stored[0].OccurredAt
	if !slices.Equal(failures.ids, []string{"fresh", "missing"}) || !failures.from.Equal(links.occurrences[1].OccurredAt) || failures.to.Before(stored) {
		t.Fatalf("lookup ids=%v from=%v to=%v; the stored event at %v falls outside", failures.ids, failures.from, failures.to, stored)
	}
	filled := occurrences[0]
	if filled.ID != "o1" || filled.ServiceName != "checkout" || filled.Operation != "POST /pay" || filled.HTTPStatus == nil || *filled.HTTPStatus != 503 {
		t.Fatalf("retained occurrence lacks its ClickHouse details: %+v", filled)
	}
	for _, kept := range occurrences[1:] {
		if kept.ServiceName != "incident-service" || kept.ErrorType != "IncidentError" || kept.EventType != "" {
			t.Fatalf("an occurrence without telemetry must keep the incident's fields: %+v", kept)
		}
	}
	events, err := service.ListIncidentEvents(context.Background(), "project", "environment", "incident", 10, time.Time{}, "")
	if err != nil {
		t.Fatal(err)
	}
	// The page cursor is the link's timestamp, so the filled event keeps it.
	if events[0].ServiceName != "checkout" || !events[0].OccurredAt.Equal(links.events[0].OccurredAt) {
		t.Fatalf("filled event = %+v", events[0])
	}
}

func TestIncidentTimelineSkipsClickHouseWhenEverythingExpired(t *testing.T) {
	links, failures := timelineFixture()
	service := New(nil, nil, nil, failures, links, &testCutoff{value: timelineCutoff.Add(24 * time.Hour)})
	occurrences, err := service.ListIncidentOccurrences(context.Background(), "project", "environment", "incident", 10, time.Time{}, "")
	if err != nil || len(occurrences) != 3 || failures.ids != nil {
		t.Fatalf("occurrences=%d lookups=%v err=%v; expired events must not reach ClickHouse", len(occurrences), failures.ids, err)
	}
}

func TestIncidentTimelineReportsClickHouseFailures(t *testing.T) {
	links, failures := timelineFixture()
	failures.err = errors.New("ClickHouse unavailable")
	service := New(nil, nil, nil, failures, links, &testCutoff{value: timelineCutoff})
	if _, err := service.ListIncidentOccurrences(context.Background(), "project", "environment", "incident", 10, time.Time{}, ""); !errors.Is(err, failures.err) {
		t.Fatalf("err = %v, want the ClickHouse failure", err)
	}
}
