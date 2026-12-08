package incidents

import (
	"context"
	"fmt"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/issue"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// upsertIssues adds each group's fresh events to its issue and keeps the issue id on the group.
func upsertIssues(ctx context.Context, queries *sqlcstore.Queries, ingestion config.IngestionConfig, groups []*fingerprintGroup) error {
	parameters := sqlcstore.UpsertIssuesParams{
		ProjectID: ingestion.ProjectID, EnvironmentID: ingestion.EnvironmentID, ChangedAt: time.Now().UTC(),
	}
	byFingerprint := make(map[string]*fingerprintGroup, len(groups))
	for _, group := range groups {
		var tracked []telemetry.Event
		for _, event := range group.fresh {
			if issue.Tracked(event) {
				tracked = append(tracked, event)
			}
		}
		if len(tracked) == 0 {
			continue
		}
		byFingerprint[group.fingerprint] = group
		first, latest := tracked[0], tracked[len(tracked)-1]
		details := newestDetails(tracked, time.Time{})
		parameters.Ids = append(parameters.Ids, telemetry.DeterministicID(first.Timestamp, "issue", ingestion.ProjectID, ingestion.EnvironmentID, group.fingerprint))
		parameters.Fingerprints = append(parameters.Fingerprints, group.fingerprint)
		parameters.PrimaryServices = append(parameters.PrimaryServices, first.ServiceName)
		parameters.Titles = append(parameters.Titles, incident.Title(latest))
		parameters.ErrorTypes = append(parameters.ErrorTypes, details.errorType)
		parameters.ErrorMessages = append(parameters.ErrorMessages, details.errorMessage)
		parameters.FirstSeenAts = append(parameters.FirstSeenAts, first.Timestamp)
		parameters.LastSeenAts = append(parameters.LastSeenAts, latest.Timestamp)
		parameters.OccurrenceCounts = append(parameters.OccurrenceCounts, int64(len(tracked)))
		firstRelease, lastRelease := releases(tracked)
		parameters.FirstReleases = append(parameters.FirstReleases, firstRelease)
		parameters.LastReleases = append(parameters.LastReleases, lastRelease)
	}
	if len(parameters.Ids) == 0 {
		return nil
	}
	rows, upsertError := queries.UpsertIssues(ctx, parameters)
	if upsertError != nil {
		return fmt.Errorf("upsert issues: %w", upsertError)
	}
	for _, row := range rows {
		byFingerprint[row.Fingerprint].issueID = row.ID
	}
	return nil
}

// releases returns the service versions of the oldest and newest events that report one.
func releases(events []telemetry.Event) (first, last string) {
	for _, event := range events {
		if event.ServiceVersion == "" {
			continue
		}
		if first == "" {
			first = event.ServiceVersion
		}
		last = event.ServiceVersion
	}
	return first, last
}
