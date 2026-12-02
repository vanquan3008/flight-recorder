package outbox_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestOutboxClaimsAreDisjointAcrossReplicasAndRecoverAfterACrash(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	webhook, err := database.CreateWebhook(ctx, scope.ProjectID, auth.Actor{}, notificationdomain.CreateWebhookParams{Name: "claims", URL: "https://example.com/hook", Events: []string{"incident.opened"}})
	if err != nil {
		t.Fatal(err)
	}
	mine := map[string]bool{}
	for index := range 12 {
		id := telemetry.DeterministicID(time.Now(), "claim", scope.ProjectID, fmt.Sprint(index))
		mine[id] = true
		if _, err := database.Pool.Exec(ctx, `INSERT INTO webhook_deliveries (id, project_id, webhook_id, event_type, payload, status, attempt, max_attempts, next_attempt_at, created_at, updated_at)
			VALUES ($1, $2, $3, 'incident.opened', '{}', 'pending', 0, 3, now() - interval '1 minute', now(), now())`, id, scope.ProjectID, webhook.Webhook.ID); err != nil {
			t.Fatal(err)
		}
	}
	claimAll := func(replicas []*pgtest.Database) (claimed map[string]int) {
		claimed = map[string]int{}
		var mutex sync.Mutex
		pgtest.RunOnReplicas(replicas, func(_ int, replica *pgtest.Database) error {
			for {
				batch, err := replica.ClaimDueDeliveries(ctx, 2)
				if err != nil {
					return err
				}
				mutex.Lock()
				for _, delivery := range batch {
					if mine[delivery.ID] {
						claimed[delivery.ID]++
					}
				}
				mutex.Unlock()
				if len(batch) == 0 {
					return nil
				}
			}
		})
		return claimed
	}

	replicas := []*pgtest.Database{pgtest.OpenReplica(t), pgtest.OpenReplica(t), pgtest.OpenReplica(t), pgtest.OpenReplica(t)}
	claimed := claimAll(replicas)
	if len(claimed) != 12 {
		t.Fatalf("claimed %d of 12 deliveries", len(claimed))
	}
	for id, times := range claimed {
		if times != 1 {
			t.Fatalf("delivery %s was claimed by %d replicas at once", id, times)
		}
	}
	if again := claimAll(replicas); len(again) != 0 {
		t.Fatalf("%d deliveries were handed out again while their lease was live", len(again))
	}

	// The replica that held the leases crashed: they age past the lease and another claims them.
	if _, err := database.Pool.Exec(ctx, "UPDATE webhook_deliveries SET updated_at = now() - interval '7 minutes' WHERE project_id = $1 AND status = 'sending'", scope.ProjectID); err != nil {
		t.Fatal(err)
	}
	var finished string
	for id := range mine {
		finished = id
		break
	}
	// The crashed replica's request still finishes: its lease has expired but nobody claimed it
	// again, so attempt 1 still holds the lease and its outcome is recorded.
	if err := database.RecordDeliveryOutcome(ctx, notificationdomain.DeliveryOutcome{
		DeliveryID: finished, WebhookID: webhook.Webhook.ID, ProjectID: scope.ProjectID, Attempt: 1, HTTPStatus: 200, Succeeded: true,
	}); err != nil {
		t.Fatal(err)
	}
	recovered := claimAll(replicas)
	if len(recovered) != 11 || recovered[finished] != 0 {
		t.Fatalf("recovered %d deliveries (finished one reclaimed: %t), want the 11 unfinished", len(recovered), recovered[finished] != 0)
	}
}
