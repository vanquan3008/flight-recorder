package alerts_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func definition(name string) alert.Definition {
	return alert.Definition{Name: name, Metric: alert.MetricErrorRate, Threshold: 5, WindowMinutes: 5, MinRequests: 20, Severity: alert.SeverityCritical}
}

func create(t *testing.T, database *pgtest.Database, scope config.IngestionConfig, wanted alert.Definition) alert.Rule {
	t.Helper()
	rule, err := database.CreateAlertRule(context.Background(), scope.ProjectID, scope.EnvironmentID, auth.Actor{}, wanted, true)
	if err != nil {
		t.Fatal(err)
	}
	return rule
}

// evaluate advances one service by a sample with the given errors per 100 requests and saves it.
func evaluate(t *testing.T, database *pgtest.Database, scope config.IngestionConfig, end time.Time, errorCount int64, quiet bool) alert.Step {
	t.Helper()
	rules, err := database.EnabledAlertRules(context.Background(), scope.ProjectID, scope.EnvironmentID)
	if err != nil || len(rules) != 1 {
		t.Fatalf("rules = %+v, %v", rules, err)
	}
	var previous *alert.State
	if len(rules[0].Alerts) > 0 {
		previous = &rules[0].Alerts[0]
	}
	sample := alert.Sample{Service: "checkout", End: end, Requests: 100, Errors: errorCount}
	step := rules[0].Advance(previous, sample)
	if err := database.SaveAlertStep(context.Background(), scope, rules[0], previous, step, sample, quiet); err != nil {
		t.Fatal(err)
	}
	return step
}

func incidentStatus(t *testing.T, database *pgtest.Database, scope config.IngestionConfig) string {
	t.Helper()
	var statuses string
	if err := database.Pool.QueryRow(context.Background(), "SELECT COALESCE(string_agg(status, ',' ORDER BY first_seen_at), '') FROM incidents WHERE project_id = $1", scope.ProjectID).Scan(&statuses); err != nil {
		t.Fatal(err)
	}
	return statuses
}

func deliveries(t *testing.T, database *pgtest.Database, scope config.IngestionConfig, event string) int {
	t.Helper()
	return pgtest.CountRows(t, database, "SELECT count(*) FROM webhook_deliveries WHERE project_id = $1 AND event_type = $2", scope.ProjectID, event)
}

func subscribe(t *testing.T, database *pgtest.Database, scope config.IngestionConfig) {
	t.Helper()
	hook := pgtest.CreateWebhook(t, database, scope, "alerts")
	if _, err := database.Pool.Exec(context.Background(), "UPDATE webhooks SET events = ARRAY['incident.opened', 'incident.resolved'] WHERE id = $1", hook); err != nil {
		t.Fatal(err)
	}
}

func TestFiringAlertOpensOneIncidentAndRecoveryResolvesItIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	subscribe(t, database, scope)
	create(t, database, scope, definition("Too many errors"))
	start := time.Now().UTC().Truncate(time.Minute).Add(-20 * time.Minute)
	at := func(minute int) time.Time { return start.Add(time.Duration(minute) * time.Minute) }

	evaluate(t, database, scope, at(0), 9, false)
	evaluate(t, database, scope, at(1), 12, false)
	var title, severity, message string
	var occurrences, evidence int
	if err := database.Pool.QueryRow(context.Background(), `SELECT title, severity, error_message, occurrence_count,
		(SELECT count(*) FROM incident_evidence WHERE incident_id = incidents.id) FROM incidents WHERE project_id = $1`, scope.ProjectID).
		Scan(&title, &severity, &message, &occurrences, &evidence); err != nil {
		t.Fatal(err)
	}
	if title != "checkout: Too many errors" || severity != "CRITICAL" || message != "Error rate 12% over 5 minutes, above 5%" || occurrences != 2 || evidence != 2 {
		t.Fatalf("incident = %q %s %q occurrences=%d evidence=%d", title, severity, message, occurrences, evidence)
	}
	if opened := deliveries(t, database, scope, "incident.opened"); opened != 1 {
		t.Fatalf("opened deliveries = %d, want 1 for the whole alert", opened)
	}
	if issues := pgtest.CountRows(t, database, "SELECT count(*) FROM issues WHERE project_id = $1", scope.ProjectID); issues != 0 {
		t.Fatalf("an alert describes a trend and must not become an issue: %d", issues)
	}

	recovered := false
	for minute := 2; minute <= 7; minute++ {
		recovered = evaluate(t, database, scope, at(minute), 0, false).Recovered
	}
	if !recovered || incidentStatus(t, database, scope) != "RESOLVED" || deliveries(t, database, scope, "incident.resolved") != 1 {
		t.Fatalf("recovered=%t status=%s resolved deliveries=%d", recovered, incidentStatus(t, database, scope), deliveries(t, database, scope, "incident.resolved"))
	}
	if states := pgtest.CountRows(t, database, "SELECT count(*) FROM alert_states"); states != 0 {
		t.Fatalf("a recovered service must have no state: %d", states)
	}

	// The same failure soon after reopens the incident instead of opening another.
	evaluate(t, database, scope, time.Now().UTC().Truncate(time.Minute).Add(time.Minute), 30, false)
	if status := incidentStatus(t, database, scope); status != "OPEN" || deliveries(t, database, scope, "incident.opened") != 2 {
		t.Fatalf("status=%s opened deliveries=%d", status, deliveries(t, database, scope, "incident.opened"))
	}
}

func TestRecoveryLeavesAnIncidentSomeoneWorksOnIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	create(t, database, scope, definition("Errors"))
	start := time.Now().UTC().Truncate(time.Minute).Add(-20 * time.Minute)
	evaluate(t, database, scope, start, 9, false)
	if _, err := database.Pool.Exec(context.Background(), "UPDATE incidents SET status = 'INVESTIGATING' WHERE project_id = $1", scope.ProjectID); err != nil {
		t.Fatal(err)
	}
	for minute := 1; minute <= 6; minute++ {
		evaluate(t, database, scope, start.Add(time.Duration(minute)*time.Minute), 0, false)
	}
	if status := incidentStatus(t, database, scope); status != "INVESTIGATING" {
		t.Fatalf("status = %s", status)
	}
}

func TestSnoozedAlertKeepsStateWithoutAnIncidentIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	create(t, database, scope, definition("Errors"))
	start := time.Now().UTC().Truncate(time.Minute).Add(-20 * time.Minute)
	evaluate(t, database, scope, start, 9, true)
	rules, err := database.ListAlertRules(context.Background(), scope.ProjectID, scope.EnvironmentID, 50, time.Time{}, "")
	if err != nil || len(rules[0].Alerts) != 1 || rules[0].Alerts[0].Status != alert.StatusFiring || incidentStatus(t, database, scope) != "" {
		t.Fatalf("rules = %+v, %v, incidents %q", rules, err, incidentStatus(t, database, scope))
	}
	evaluate(t, database, scope, start.Add(time.Minute), 9, false)
	if status := incidentStatus(t, database, scope); status != "OPEN" {
		t.Fatalf("an alert that outlasts its snooze must open an incident: %q", status)
	}
}

func TestStaleEvaluationIsDroppedIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	rule := create(t, database, scope, definition("Errors"))
	end := time.Now().UTC().Truncate(time.Minute)
	stricter := definition("Errors")
	stricter.Threshold = 50
	if _, err := database.UpdateAlertRule(context.Background(), scope.ProjectID, scope.EnvironmentID, rule.ID, auth.Actor{}, stricter, nil); err != nil {
		t.Fatal(err)
	}
	sample := alert.Sample{Service: "checkout", End: end, Requests: 100, Errors: 9}
	if err := database.SaveAlertStep(context.Background(), scope, rule, nil, rule.Advance(nil, sample), sample, false); err != nil {
		t.Fatal(err)
	}
	if status := incidentStatus(t, database, scope); status != "" {
		t.Fatalf("the old condition opened an incident: %s", status)
	}
	if err := database.MarkAlertRulesEvaluated(context.Background(), scope.ProjectID, []alert.Rule{rule}, end); err != nil {
		t.Fatal(err)
	}
	if marked := pgtest.CountRows(t, database, "SELECT count(*) FROM alert_rules WHERE id = $1 AND evaluated_at IS NOT NULL", rule.ID); marked != 0 {
		t.Fatal("a changed rule was marked as evaluated")
	}
}

func TestRuleChangesIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx, actor := context.Background(), auth.Actor{}
	rule := create(t, database, scope, definition("Errors"))
	end := time.Now().UTC().Truncate(time.Minute)
	evaluate(t, database, scope, end, 9, false)

	renamed := definition("Errors in checkout")
	updated, err := database.UpdateAlertRule(ctx, scope.ProjectID, scope.EnvironmentID, rule.ID, actor, renamed, nil)
	if err != nil || !updated.Enabled || len(updated.Alerts) != 1 {
		t.Fatalf("a rename must keep the alert: %+v, %v", updated, err)
	}
	until := end.Add(time.Hour)
	if snoozed, err := database.SnoozeAlertRule(ctx, scope.ProjectID, scope.EnvironmentID, rule.ID, actor, until); err != nil || !snoozed.Snoozed(end) {
		t.Fatalf("snoozed = %+v, %v", snoozed, err)
	}
	if woken, err := database.SnoozeAlertRule(ctx, scope.ProjectID, scope.EnvironmentID, rule.ID, actor, time.Time{}); err != nil || woken.SnoozedUntil != nil {
		t.Fatalf("woken = %+v, %v", woken, err)
	}
	off := false
	if updated, err = database.UpdateAlertRule(ctx, scope.ProjectID, scope.EnvironmentID, rule.ID, actor, renamed, &off); err != nil || updated.Enabled || len(updated.Alerts) != 0 {
		t.Fatalf("turning a rule off must end its alerts: %+v, %v", updated, err)
	}
	if enabled, err := database.EnabledAlertRules(ctx, scope.ProjectID, scope.EnvironmentID); err != nil || len(enabled) != 0 {
		t.Fatalf("enabled = %+v, %v", enabled, err)
	}
	if _, err := database.CreateAlertRule(ctx, scope.ProjectID, scope.EnvironmentID, actor, renamed, true); !errors.Is(err, alert.ErrNameExists) {
		t.Fatalf("duplicate name: %v", err)
	}
	other := "01900000-0000-7000-8000-0000000000ff"
	if err := database.DeleteAlertRule(ctx, scope.ProjectID, other, rule.ID, actor); !errors.Is(err, alert.ErrRuleNotFound) {
		t.Fatalf("a rule of another environment must not be found: %v", err)
	}
	if err := database.DeleteAlertRule(ctx, scope.ProjectID, scope.EnvironmentID, rule.ID, actor); err != nil {
		t.Fatal(err)
	}
	if incidentStatus(t, database, scope) != "OPEN" {
		t.Fatal("deleting a rule must keep its incident")
	}
	var actions string
	if err := database.Pool.QueryRow(ctx, "SELECT string_agg(action, ',' ORDER BY created_at, id) FROM audit_events WHERE project_id = $1 AND target_type = 'alert_rule'", scope.ProjectID).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if want := "alert_rule.created,alert_rule.updated,alert_rule.snoozed,alert_rule.snoozed,alert_rule.updated,alert_rule.deleted"; actions != want {
		t.Fatalf("audit = %s", actions)
	}
}

func TestRuleLimitHoldsUnderConcurrencyIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	const attempts = alert.MaxRulesPerEnvironment + 6
	var (
		wait    sync.WaitGroup
		mu      sync.Mutex
		refused int
	)
	for index := range attempts {
		wait.Go(func() {
			_, err := database.CreateAlertRule(context.Background(), scope.ProjectID, scope.EnvironmentID, auth.Actor{}, definition(fmt.Sprintf("rule %d", index)), true)
			if errors.Is(err, alert.ErrTooManyRules) {
				mu.Lock()
				refused++
				mu.Unlock()
			} else if err != nil {
				t.Error(err)
			}
		})
	}
	wait.Wait()
	if count := pgtest.CountRows(t, database, "SELECT count(*) FROM alert_rules WHERE project_id = $1", scope.ProjectID); count != alert.MaxRulesPerEnvironment || refused != 6 {
		t.Fatalf("rules=%d refused=%d", count, refused)
	}
	page, err := database.ListAlertRules(context.Background(), scope.ProjectID, scope.EnvironmentID, 20, time.Time{}, "")
	if err != nil || len(page) != 21 {
		t.Fatalf("page = %d, %v", len(page), err)
	}
	last := page[19]
	next, err := database.ListAlertRules(context.Background(), scope.ProjectID, scope.EnvironmentID, 50, last.CreatedAt, last.ID)
	if err != nil || len(next) != 30 || strings.EqualFold(next[0].ID, last.ID) {
		t.Fatalf("next page = %d, %v", len(next), err)
	}
}
