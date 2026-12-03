package webhooks

import (
	"testing"

	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

func TestEndpointKeepsNoCredential(t *testing.T) {
	for raw, want := range map[string]string{
		"https://hooks.slack.com/services/T000/B000/secret":    "https://hooks.slack.com",
		"https://user:password@example.com/hook?token=private": "https://example.com",
		"https://example.com:8443/hook":                        "https://example.com:8443",
		"not a url":                                            "",
	} {
		if got := endpoint(raw); got != want {
			t.Errorf("endpoint(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestWebhookChangesListOnlyChangedFields(t *testing.T) {
	before := sqlcstore.LockWebhookRow{Name: "pager", URL: "https://example.com/a", Events: []string{"incident.opened"}, Enabled: true}
	same := notificationdomain.Webhook{Name: "pager", URL: "https://example.com/a", Events: []string{"incident.opened"}, Enabled: true}
	if changes := webhookChanges(before, same); len(changes) != 0 {
		t.Fatalf("unchanged webhook produced %v", changes)
	}
	// A new path behind the same host is still a recorded change.
	changed := same
	changed.URL, changed.Enabled = "https://example.com/b", false
	changes := webhookChanges(before, changed)
	if len(changes) != 2 || changes["endpoint"] != (fieldChange{"https://example.com", "https://example.com"}) || changes["enabled"] != (fieldChange{true, false}) {
		t.Fatalf("changes = %v", changes)
	}
}
