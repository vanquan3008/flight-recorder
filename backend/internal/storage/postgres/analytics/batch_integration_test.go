package analytics_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestDetectedEvidenceBatchFailureRollsBackIncident(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	pgtest.CreateWebhook(t, database, scope, "detector-atomic")
	end := time.Now().UTC().Truncate(time.Second)
	first := analysis.Evidence{SignalType: "span", EntityType: "service", EntityID: "service:api", MetricName: "latency", Direction: "increase", WindowStartedAt: end.Add(-5 * time.Minute), WindowEndedAt: end, Summary: "latency rose"}
	second := first
	second.MetricName, second.Direction = "error_rate", "invalid"
	if err := database.PersistObservabilityIncident(ctx, scope, "api", end, []analysis.Evidence{first, second}); err == nil {
		t.Fatal("invalid second evidence row succeeded")
	}
	for _, table := range []string{"incidents", "incident_occurrences", "incident_evidence", "webhook_deliveries"} {
		if got := pgtest.CountRows(t, database, "SELECT count(*) FROM "+table+" WHERE project_id = $1", scope.ProjectID); got != 0 {
			t.Fatalf("failed evidence batch left %d rows in %s", got, table)
		}
	}
	second.Direction = "increase"
	for range 2 {
		if err := database.PersistObservabilityIncident(ctx, scope, "api", end, []analysis.Evidence{first, second}); err != nil {
			t.Fatal(err)
		}
	}
	for table, want := range map[string]int{"incidents": 1, "incident_occurrences": 1, "incident_evidence": 2, "webhook_deliveries": 1} {
		if got := pgtest.CountRows(t, database, "SELECT count(*) FROM "+table+" WHERE project_id = $1", scope.ProjectID); got != want {
			t.Fatalf("retry left %d rows in %s, want %d", got, table, want)
		}
	}
}
