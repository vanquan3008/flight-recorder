package analytics_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestReplicasDetectingTheSameWindowOpenOneIncident(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	if _, err := database.CreateWebhook(ctx, scope.ProjectID, auth.Actor{}, notificationdomain.CreateWebhookParams{Name: "detected", URL: "https://example.com/hook", Events: []string{"incident.opened"}}); err != nil {
		t.Fatal(err)
	}
	end := time.Now().UTC().Truncate(time.Minute)
	evidence := []analysis.Evidence{
		{SignalType: "span", EntityType: "service", EntityID: "service:api", MetricName: "error_rate", Direction: "increase", ObservedValue: 0.5, BaselineValue: 0.01, ChangeRatio: 50, WindowStartedAt: end.Add(-5 * time.Minute), WindowEndedAt: end, Summary: "error rate rose"},
		{SignalType: "span", EntityType: "service", EntityID: "service:api", MetricName: "latency", Direction: "increase", ObservedValue: 900, BaselineValue: 100, ChangeRatio: 9, WindowStartedAt: end.Add(-5 * time.Minute), WindowEndedAt: end, Summary: "latency rose"},
	}
	replicas := []*pgtest.Database{pgtest.OpenReplica(t), pgtest.OpenReplica(t), pgtest.OpenReplica(t)}
	for _, err := range pgtest.RunOnReplicas(replicas, func(_ int, replica *pgtest.Database) error {
		return replica.PersistObservabilityIncident(ctx, scope, "api", end, slices.Clone(evidence))
	}) {
		if err != nil {
			t.Fatal(err)
		}
	}
	var incidents, occurrences, rows, deliveries int
	for query, target := range map[string]*int{
		"SELECT count(*) FROM incidents WHERE project_id = $1":            &incidents,
		"SELECT count(*) FROM incident_occurrences WHERE project_id = $1": &occurrences,
		"SELECT count(*) FROM incident_evidence WHERE project_id = $1":    &rows,
		"SELECT count(*) FROM webhook_deliveries WHERE project_id = $1":   &deliveries,
	} {
		if err := database.Pool.QueryRow(ctx, query, scope.ProjectID).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if incidents != 1 || occurrences != 1 || rows != 2 || deliveries != 1 {
		t.Fatalf("incidents=%d occurrences=%d evidence=%d deliveries=%d; replicas running the same scheduled window must not duplicate it", incidents, occurrences, rows, deliveries)
	}
}
