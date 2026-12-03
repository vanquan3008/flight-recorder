package outbox

import (
	"context"
	"errors"
	"strings"
	"testing"

	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
)

func TestWebhookDeliveryIDFollowsTheDomainEvent(t *testing.T) {
	const project, webhook = "6f1c2f5e-0c1d-4c1a-9f37-0a9b0c7d2e11", "0b6a3c2d-5e4f-4a1b-8c9d-1e2f3a4b5c6d"
	first := webhookDeliveryID(project, webhook, "incident.resolved", "change-1")
	if again := webhookDeliveryID(project, webhook, "incident.resolved", "change-1"); again != first {
		t.Fatalf("the same event produced delivery IDs %s and %s; a retry would notify twice", first, again)
	}
	// Two resolves by the same operator carry identical payloads; only the
	// status change distinguishes them, and each must notify.
	if second := webhookDeliveryID(project, webhook, "incident.resolved", "change-2"); second == first {
		t.Fatal("two status changes share a delivery ID; the second notification would be dropped")
	}
	if other := webhookDeliveryID(project, "9a8b7c6d-5e4f-4a3b-8c2d-1e0f9a8b7c6d", "incident.resolved", "change-1"); other == first {
		t.Fatal("two webhooks share a delivery ID for one event")
	}
}

func TestEnqueueDeliveriesRequiresAnEventKey(t *testing.T) {
	// The key check runs before the transaction is used.
	if err := EnqueueDeliveries(context.Background(), nil, "project", "incident.opened", "", map[string]any{}); err == nil {
		t.Fatal("a delivery without an event key would fall back to an ambiguous identity")
	}
}

func TestRecordAttemptParamsFenceTheClaimedAttempt(t *testing.T) {
	params := recordAttemptParams(notificationdomain.DeliveryOutcome{DeliveryID: "delivery", WebhookID: "webhook", ProjectID: "project", Attempt: 2})
	// The attempt number is the lease fence: without it a stale worker could overwrite the result
	// of the worker that reclaimed its expired lease.
	if params.Attempt != 2 {
		t.Fatalf("attempt = %d, want the claimed attempt 2", params.Attempt)
	}
	if params.NextAttemptAt.IsZero() {
		t.Fatal("a missing retry time must default to now, not the zero time")
	}
	if params.HTTPStatus != nil {
		t.Fatalf("http status = %v, want NULL when no response arrived", *params.HTTPStatus)
	}
}

func TestUndecryptableOutcomeFailsOnlyThatDelivery(t *testing.T) {
	attempt := notificationdomain.DeliveryAttempt{Delivery: notificationdomain.Delivery{ID: "delivery", WebhookID: "webhook", Attempt: 1}, ProjectID: "project"}
	outcome := undecryptableOutcome(attempt, errors.New("webhook secret authentication failed"))
	if !outcome.Permanent || outcome.Succeeded {
		t.Fatalf("outcome = %+v, want a permanent failure", outcome)
	}
	if outcome.DeliveryID != "delivery" || outcome.WebhookID != "webhook" || outcome.ProjectID != "project" || outcome.Attempt != 1 {
		t.Fatalf("outcome = %+v, want it addressed to the claimed delivery and attempt", outcome)
	}
	if !strings.HasPrefix(outcome.LastError, "decrypt webhook secret: ") {
		t.Fatalf("last error = %q, want the cause recorded for operators", outcome.LastError)
	}
}
