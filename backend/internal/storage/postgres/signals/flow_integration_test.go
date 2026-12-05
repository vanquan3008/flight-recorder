package signals_test

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	notificationdomain "github.com/vanquan3008/tracepilot/internal/domain/notification"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestErrorSpanIngestCommitsIncidentEvidenceAndOutbox(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	for _, name := range []string{"first", "second"} {
		if _, err := database.CreateWebhook(ctx, scope.ProjectID, auth.Actor{}, notificationdomain.CreateWebhookParams{Name: name, URL: "https://example.com/hook", Events: []string{"incident.opened"}}); err != nil {
			t.Fatal(err)
		}
	}
	later := time.Now().UTC().Truncate(time.Second)
	one := pgtest.Span(scope, "api", later, "1111111111111111", "")
	one.Status = "ERROR"
	two := pgtest.Span(scope, "api", later.Add(-time.Minute), "2222222222222222", "")
	two.Status = "ERROR"
	for _, event := range []telemetry.Event{one, two, one} {
		if err := database.RecordFailures(ctx, scope, []telemetry.Event{event}); err != nil {
			t.Fatal(err)
		}
	}
	var incidents, occurrences, deliveries, evidence int
	var first, last time.Time
	if err := database.Pool.QueryRow(ctx, `SELECT count(*),min(first_seen_at),max(last_seen_at) FROM incidents WHERE project_id=$1`, scope.ProjectID).Scan(&incidents, &first, &last); err != nil {
		t.Fatal(err)
	}
	for table, target := range map[string]*int{"incident_occurrences": &occurrences, "webhook_deliveries": &deliveries, "incident_evidence": &evidence} {
		if err := database.Pool.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE project_id=$1", scope.ProjectID).Scan(target); err != nil {
			t.Fatal(err)
		}
	}
	if incidents != 1 || occurrences != 2 || deliveries != 2 || evidence != 2 || !first.Equal(two.Timestamp) || !last.Equal(one.Timestamp) {
		t.Fatalf("incident=%d occurrence=%d delivery=%d evidence=%d window=%s..%s", incidents, occurrences, deliveries, evidence, first, last)
	}
}
