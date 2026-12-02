package outbox_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/outbox"
)

func TestWebhookFanoutCommitsTogetherAndDeduplicatesRetries(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	for index := range 8 {
		pgtest.CreateWebhook(t, database, scope, fmt.Sprint("fanout-", index))
	}
	aborted := errors.New("abort caller transaction")
	err := pgx.BeginFunc(ctx, database.Pool, func(tx pgx.Tx) error {
		if err := outbox.EnqueueDeliveries(ctx, tx, scope.ProjectID, "incident.opened", "event", map[string]string{"incident_id": "test"}); err != nil {
			return err
		}
		return aborted
	})
	if !errors.Is(err, aborted) {
		t.Fatal(err)
	}
	if got := pgtest.CountRows(t, database, "SELECT count(*) FROM webhook_deliveries WHERE project_id = $1", scope.ProjectID); got != 0 {
		t.Fatalf("rolled-back transaction left %d deliveries", got)
	}
	for range 2 {
		if err := pgx.BeginFunc(ctx, database.Pool, func(tx pgx.Tx) error {
			return outbox.EnqueueDeliveries(ctx, tx, scope.ProjectID, "incident.opened", "event", map[string]string{"incident_id": "test"})
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got := pgtest.CountRows(t, database, `SELECT count(DISTINCT webhook_id) FROM webhook_deliveries
		WHERE project_id = $1 AND payload->'payload'->>'incident_id' = 'test'`, scope.ProjectID); got != 8 {
		t.Fatalf("fanout reached %d webhooks, want 8", got)
	}
	if got := pgtest.CountRows(t, database, "SELECT count(*) FROM webhook_deliveries WHERE project_id = $1", scope.ProjectID); got != 8 {
		t.Fatalf("retry left %d deliveries, want 8", got)
	}
}
