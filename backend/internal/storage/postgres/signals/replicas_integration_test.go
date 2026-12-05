package signals_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestReplicasIngestingTheSameRetriedBatchStoreItOnce(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	if _, err := database.CreateWebhook(ctx, scope.ProjectID, auth.Actor{}, notificationdomain.CreateWebhookParams{Name: "opened", URL: "https://example.com/hook", Events: []string{"incident.opened"}}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC().Truncate(time.Second).Add(-time.Minute)
	var batch []telemetry.Event
	for index := range 40 {
		event := pgtest.Span(scope, "api", at.Add(time.Duration(index)*time.Millisecond), fmt.Sprintf("%016x", index+1), "")
		event.Status, event.ErrorMessage = "ERROR", fmt.Sprintf("order %d not found", index)
		batch = append(batch, event)
	}
	reversed := slices.Clone(batch)
	slices.Reverse(reversed)
	replicas := []*pgtest.Database{pgtest.OpenReplica(t), pgtest.OpenReplica(t), pgtest.OpenReplica(t)}
	// One exporter retried through three replicas, two of them seeing the batch in another order.
	for _, err := range pgtest.RunOnReplicas(replicas, func(index int, replica *pgtest.Database) error {
		if index == 1 {
			return replica.RecordFailures(ctx, scope, reversed)
		}
		return replica.RecordFailures(ctx, scope, batch)
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}

	var occurrences, incidents, occurrenceCount, deliveries int
	for query, target := range map[string]*int{
		"SELECT count(*) FROM incident_occurrences WHERE project_id = $1":                &occurrences,
		"SELECT count(*) FROM incidents WHERE project_id = $1":                           &incidents,
		"SELECT COALESCE(sum(occurrence_count), 0) FROM incidents WHERE project_id = $1": &occurrenceCount,
		"SELECT count(*) FROM webhook_deliveries WHERE project_id = $1":                  &deliveries,
	} {
		if err := database.Pool.QueryRow(ctx, query, scope.ProjectID).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if occurrences != 40 || incidents != 1 || occurrenceCount != 40 || deliveries != 1 {
		t.Fatalf("occurrences=%d incidents=%d counted=%d deliveries=%d; three replicas must leave exactly one copy and one notification",
			occurrences, incidents, occurrenceCount, deliveries)
	}
}
