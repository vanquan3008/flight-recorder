package webhooks_test

import (
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestFailedDeliveryIsSentAgainIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	actor := auth.Actor{UserID: pgtest.User(t, database).ID}
	webhookID := pgtest.CreateWebhook(t, database, scope, "pager")
	deliveryID, err := telemetry.NewUUID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Pool.Exec(t.Context(), `INSERT INTO webhook_deliveries (id, project_id, webhook_id, event_type, payload, status, attempt, max_attempts, last_error)
		VALUES ($1, $2, $3, 'incident.opened', '{"event":"incident.opened"}', 'failed', 3, 3, 'webhook returned HTTP 500')`, deliveryID, scope.ProjectID, webhookID); err != nil {
		t.Fatal(err)
	}
	redeliver := func() (notificationdomain.Delivery, error) {
		return database.RedeliverWebhook(t.Context(), scope.ProjectID, webhookID, deliveryID, actor)
	}

	queued, err := redeliver()
	if err != nil || queued.ID != deliveryID || queued.Status != "pending" || queued.Attempt != 3 || queued.MaxAttempts != 6 {
		t.Fatalf("requeued = %+v, %v", queued, err)
	}
	if _, err := redeliver(); !errors.Is(err, notificationdomain.ErrDeliveryActive) {
		t.Fatalf("redelivering a pending delivery: %v", err)
	}
	claimed, err := database.ClaimDueDeliveries(t.Context(), 100)
	if err != nil || len(claimed) != 1 || claimed[0].ID != deliveryID || claimed[0].Attempt != 4 {
		t.Fatalf("claimed = %+v, %v", claimed, err)
	}

	// A worker that hung on attempt 3 reports late: the new attempt must not take its outcome.
	outcome := notificationdomain.DeliveryOutcome{DeliveryID: deliveryID, WebhookID: webhookID, ProjectID: scope.ProjectID, Attempt: 3, LastError: "late", Permanent: true, NextAttemptAt: time.Now()}
	if err := database.RecordDeliveryOutcome(t.Context(), outcome); err != nil {
		t.Fatal(err)
	}
	outcome.Attempt, outcome.Succeeded, outcome.LastError, outcome.HTTPStatus = 4, true, "", 200
	if err := database.RecordDeliveryOutcome(t.Context(), outcome); err != nil {
		t.Fatal(err)
	}
	history, err := database.ListWebhookDeliveries(t.Context(), scope.ProjectID, notificationdomain.DeliveryFilter{WebhookID: webhookID, Limit: 10})
	if err != nil || len(history) != 1 || history[0].Status != "succeeded" || history[0].LastError != "" {
		t.Fatalf("history = %+v, %v", history, err)
	}

	if entries := pgtest.CountRows(t, database, "SELECT count(*) FROM audit_events WHERE project_id = $1 AND action = 'webhook.redelivered' AND actor_user_id = $2", scope.ProjectID, actor.UserID); entries != 1 {
		t.Fatalf("%d audit entries, want 1", entries)
	}
	if _, err := database.Pool.Exec(t.Context(), "UPDATE webhooks SET enabled = false WHERE id = $1", webhookID); err != nil {
		t.Fatal(err)
	}
	if _, err := redeliver(); !errors.Is(err, notificationdomain.ErrWebhookDisabled) {
		t.Fatalf("redelivering to a disabled webhook: %v", err)
	}
	if _, err := database.RedeliverWebhook(t.Context(), scope.ProjectID, deliveryID, deliveryID, actor); !errors.Is(err, notificationdomain.ErrDeliveryNotFound) {
		t.Fatalf("redelivering through another webhook: %v", err)
	}
}
