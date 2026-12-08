package telemetryquery

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/issue"
)

func TestLatestIssueEventReadsUpToTheIssueLastSeen(t *testing.T) {
	failures := &failureProbe{}
	lastSeen := timelineCutoff.Add(48 * time.Hour)
	service := New(nil, nil, nil, failures, nil, &testCutoff{value: timelineCutoff})
	event, found, err := service.LatestIssueEvent(context.Background(), "project", "environment", issue.Issue{Fingerprint: "fp", LastSeenAt: lastSeen})
	if err != nil || !found || event.EventID != "latest" {
		t.Fatalf("event=%+v found=%t err=%v", event, found, err)
	}
	if failures.ids[0] != "fp" || !failures.from.Equal(lastSeen.Add(-latestEventWindow)) || !failures.to.Equal(lastSeen.Add(linkPrecision)) {
		t.Fatalf("read %v in [%s, %s], want the fingerprint in the day before last seen", failures.ids, failures.from, failures.to)
	}
}

func TestLatestIssueEventStopsAtRetention(t *testing.T) {
	failures := &failureProbe{}
	service := New(nil, nil, nil, failures, nil, &testCutoff{value: timelineCutoff})
	_, found, err := service.LatestIssueEvent(context.Background(), "project", "environment", issue.Issue{Fingerprint: "fp", LastSeenAt: timelineCutoff.Add(-time.Hour)})
	if err != nil || found || failures.ids != nil {
		t.Fatalf("found=%t err=%v reads=%v, want no ClickHouse read past retention", found, err, failures.ids)
	}
	lastSeen := timelineCutoff.Add(time.Hour)
	if _, _, err := service.LatestIssueEvent(context.Background(), "project", "environment", issue.Issue{Fingerprint: "fp", LastSeenAt: lastSeen}); err != nil || !failures.from.Equal(timelineCutoff) {
		t.Fatalf("from = %s, err = %v, want the retention cutoff", failures.from, err)
	}
}
