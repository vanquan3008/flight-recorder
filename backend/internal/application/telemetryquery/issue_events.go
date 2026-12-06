package telemetryquery

import (
	"context"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/issue"
)

// latestEventWindow bounds the read for an issue's latest failure, which occurred at its last_seen_at.
const latestEventWindow = 24 * time.Hour

// LatestIssueEvent returns the issue's newest failure still within the project's retention, with
// its stack trace, or false when none is stored.
func (service *Service) LatestIssueEvent(ctx context.Context, project, environment string, record issue.Issue) (issue.Event, bool, error) {
	cutoff, err := service.retention.Cutoff(ctx, project)
	if err != nil {
		return issue.Event{}, false, err
	}
	from := later(record.LastSeenAt.Add(-latestEventWindow), cutoff)
	to := record.LastSeenAt.Add(linkPrecision)
	if to.Before(from) {
		return issue.Event{}, false, nil
	}
	return service.failures.LatestFailure(ctx, project, environment, record.Fingerprint, from, to)
}
