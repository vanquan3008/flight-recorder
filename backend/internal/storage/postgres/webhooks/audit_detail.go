package webhooks

import (
	"net/url"
	"slices"

	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// endpoint is the part of a webhook URL an audit entry may keep. Chat and incident services
// put their credential in the path or query (a Slack URL is itself the secret), so only the
// scheme and host are recorded.
func endpoint(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host
}

// fieldChange is one changed field of an audit entry.
type fieldChange struct {
	From any `json:"from"`
	To   any `json:"to"`
}

// webhookChanges lists the fields an update changed. A changed URL is always listed, even when
// its endpoint stays the same, because the rest of the URL may not be recorded.
func webhookChanges(before sqlcstore.LockWebhookRow, after notificationdomain.Webhook) map[string]fieldChange {
	changes := map[string]fieldChange{}
	if before.Name != after.Name {
		changes["name"] = fieldChange{before.Name, after.Name}
	}
	if before.URL != after.URL {
		changes["endpoint"] = fieldChange{endpoint(before.URL), endpoint(after.URL)}
	}
	if !slices.Equal(before.Events, after.Events) {
		changes["events"] = fieldChange{before.Events, after.Events}
	}
	if before.Enabled != after.Enabled {
		changes["enabled"] = fieldChange{before.Enabled, after.Enabled}
	}
	return changes
}
