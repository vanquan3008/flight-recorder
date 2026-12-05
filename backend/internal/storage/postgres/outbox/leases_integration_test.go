package outbox_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

// insertDelivery stores a delivery directly, last updated minutesAgo minutes ago.
func insertDelivery(t *testing.T, database *pgtest.Database, scope config.IngestionConfig, webhookID, label, status string, attempt, minutesAgo int) string {
	t.Helper()
	id := telemetry.DeterministicID(time.Now().UTC(), "outbox-integration", t.Name(), label)
	if _, err := database.Pool.Exec(context.Background(), `
		INSERT INTO webhook_deliveries (id, project_id, webhook_id, event_type, payload, status, attempt, max_attempts,
		                                next_attempt_at, created_at, updated_at)
		VALUES ($1, $2, $3, 'incident.opened', '{}', $4, $5, 3, now(), now(), now() - make_interval(mins => $6))`,
		id, scope.ProjectID, webhookID, status, attempt, minutesAgo); err != nil {
		t.Fatal(err)
	}
	return id
}

// claimOwn claims due deliveries and keeps this project's; the database is shared with other tests.
func claimOwn(t *testing.T, database *pgtest.Database, scope config.IngestionConfig) map[string]notificationdomain.DeliveryAttempt {
	t.Helper()
	claimed, err := database.ClaimDueDeliveries(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	own := map[string]notificationdomain.DeliveryAttempt{}
	for _, attempt := range claimed {
		if attempt.ProjectID == scope.ProjectID {
			own[attempt.ID] = attempt
		}
	}
	return own
}

type deliveryState struct {
	status    string
	attempt   int
	lastError string
}

func readDelivery(t *testing.T, database *pgtest.Database, scope config.IngestionConfig, id string) deliveryState {
	t.Helper()
	var state deliveryState
	if err := database.Pool.QueryRow(context.Background(),
		"SELECT status, attempt, COALESCE(last_error, '') FROM webhook_deliveries WHERE project_id = $1 AND id = $2",
		scope.ProjectID, id).Scan(&state.status, &state.attempt, &state.lastError); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestDeliveryLeaseFencesAStaleWorkersOutcome(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	webhookID := pgtest.CreateWebhook(t, database, scope, "fenced")
	id := insertDelivery(t, database, scope, webhookID, "delivery", "pending", 0, 0)

	// 1. The first worker claims attempt 1, then hangs past its lease.
	if first := claimOwn(t, database, scope)[id]; first.Attempt != 1 {
		t.Fatalf("first claim attempt = %d, want 1", first.Attempt)
	}
	if _, err := database.Pool.Exec(ctx, "UPDATE webhook_deliveries SET updated_at = now() - interval '7 minutes' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	// 2. A second worker reclaims the expired lease as attempt 2.
	if second := claimOwn(t, database, scope)[id]; second.Attempt != 2 {
		t.Fatalf("reclaimed attempt = %d, want 2", second.Attempt)
	}
	outcome := notificationdomain.DeliveryOutcome{DeliveryID: id, WebhookID: webhookID, ProjectID: scope.ProjectID, HTTPStatus: 200, Succeeded: true}

	// 3. The first worker's late outcome no longer holds the lease and changes nothing.
	outcome.Attempt = 1
	if err := database.RecordDeliveryOutcome(ctx, outcome); err != nil {
		t.Fatal(err)
	}
	if state := readDelivery(t, database, scope, id); state.status != "sending" || state.attempt != 2 {
		t.Fatalf("after the stale outcome: %+v, want the second worker's lease untouched", state)
	}
	// 4. The current lease holder records the result.
	outcome.Attempt = 2
	if err := database.RecordDeliveryOutcome(ctx, outcome); err != nil {
		t.Fatal(err)
	}
	if state := readDelivery(t, database, scope, id); state.status != "succeeded" {
		t.Fatalf("after the current outcome: %+v, want succeeded", state)
	}
}

func TestExpiredLeaseOnTheFinalAttemptFails(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	webhookID := pgtest.CreateWebhook(t, database, scope, "exhausted")
	exhausted := insertDelivery(t, database, scope, webhookID, "exhausted", "sending", 3, 7)
	retryable := insertDelivery(t, database, scope, webhookID, "retryable", "sending", 1, 7)

	claimed := claimOwn(t, database, scope)
	if _, again := claimed[exhausted]; again {
		t.Fatal("a delivery that used its last attempt was claimed again")
	}
	if attempt := claimed[retryable].Attempt; attempt != 2 {
		t.Fatalf("retryable delivery attempt = %d, want it reclaimed as attempt 2", attempt)
	}
	state := readDelivery(t, database, scope, exhausted)
	if state.status != "failed" || state.attempt != 3 || state.lastError != "delivery lease expired during the final attempt" {
		t.Fatalf("exhausted delivery = %+v, want failed without another attempt", state)
	}
}

func TestUndecryptableSecretFailsOnlyItsOwnDelivery(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	broken := pgtest.CreateWebhook(t, database, scope, "broken")
	healthy := pgtest.CreateWebhook(t, database, scope, "healthy")
	// A ciphertext too short to hold a nonce: what a different key or a damaged row looks like.
	if _, err := database.Pool.Exec(context.Background(), "UPDATE webhooks SET secret = 'v1:AAAA' WHERE id = $1", broken); err != nil {
		t.Fatal(err)
	}
	brokenDelivery := insertDelivery(t, database, scope, broken, "broken", "pending", 0, 0)
	healthyDelivery := insertDelivery(t, database, scope, healthy, "healthy", "pending", 0, 0)

	claimed := claimOwn(t, database, scope)
	if _, handedOut := claimed[brokenDelivery]; handedOut {
		t.Fatal("a delivery without a usable secret was handed to a worker")
	}
	if attempt, ok := claimed[healthyDelivery]; !ok || attempt.Secret == "" {
		t.Fatalf("healthy delivery = %+v (claimed %t), want it claimed with its secret", attempt, ok)
	}
	state := readDelivery(t, database, scope, brokenDelivery)
	if state.status != "failed" || state.attempt != 1 || state.lastError != "decrypt webhook secret: webhook secret is truncated" {
		t.Fatalf("broken delivery = %+v, want it failed with the decryption cause", state)
	}
}
