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
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// raceIdenticalRows runs write from many connections at once for each round,
// every connection inserting the very same row (same primary key, same natural
// key). A statement that is meant to be idempotent must let all of them
// succeed and leave one row.
func raceIdenticalRows(t *testing.T, database *pgtest.Database, rounds int, write func(ctx context.Context, queries *sqlcstore.Queries, round int) error) {
	t.Helper()
	const writers = 12
	queries := sqlcstore.New(database.Pool)
	for round := range rounds {
		var wait sync.WaitGroup
		start := make(chan struct{})
		failures := make(chan error, writers)
		for range writers {
			wait.Add(1)
			go func() {
				defer wait.Done()
				<-start
				if err := write(context.Background(), queries, round); err != nil {
					failures <- err
				}
			}()
		}
		close(start)
		wait.Wait()
		close(failures)
		for err := range failures {
			t.Fatalf("round %d: %v; an idempotent insert must absorb a concurrent identical row", round, err)
		}
	}
}

func TestIdempotentInsertsAbsorbConcurrentIdenticalRows(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	const rounds = 150
	at := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)

	t.Run("webhook delivery", func(t *testing.T) {
		hook, err := database.CreateWebhook(context.Background(), scope.ProjectID, auth.Actor{}, notificationdomain.CreateWebhookParams{Name: "race", URL: "https://example.com/hook", Events: []string{"incident.opened"}})
		if err != nil {
			t.Fatal(err)
		}
		webhookID := hook.Webhook.ID
		raceIdenticalRows(t, database, rounds, func(ctx context.Context, queries *sqlcstore.Queries, round int) error {
			return queries.EnqueueWebhookDelivery(ctx, sqlcstore.EnqueueWebhookDeliveryParams{
				ID:        telemetry.DeterministicID(at, "race-delivery", scope.ProjectID, fmt.Sprint(round)),
				ProjectID: scope.ProjectID, WebhookID: webhookID, EventType: "incident.opened", Payload: []byte("{}"),
			})
		})
		if got := pgtest.CountRows(t, database, "SELECT count(*) FROM webhook_deliveries WHERE project_id = $1", scope.ProjectID); got != rounds {
			t.Fatalf("deliveries = %d, want one per round (%d)", got, rounds)
		}
	})
}
