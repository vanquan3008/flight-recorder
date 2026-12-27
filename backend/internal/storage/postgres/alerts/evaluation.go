package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/domain/analysis"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/incidents"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// SaveAlertStep stores one service's evaluation in one transaction with what follows from it: the
// incident a firing alert opens or extends, or the one a recovered alert resolves. A rule that was
// changed, turned off or deleted since it was read is skipped; the next pass reads it again.
// quiet leaves incidents alone while a rule is snoozed, except to resolve a recovered one.
func (store *AlertStore) SaveAlertStep(ctx context.Context, ingestion config.IngestionConfig, rule alert.Rule, previous *alert.State, step alert.Step, sample alert.Sample, quiet bool) error {
	err := pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		queries := store.queries.WithTx(transaction)
		_, err := queries.HoldEvaluatedAlertRule(ctx, sqlcstore.HoldEvaluatedAlertRuleParams{
			ProjectID: ingestion.ProjectID, EnvironmentID: ingestion.EnvironmentID, ID: rule.ID, UpdatedAt: rule.UpdatedAt,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("hold alert rule: %w", err)
		}
		opened := ""
		if previous != nil {
			opened = previous.IncidentID
		}
		current := opened
		if step.Breached && !quiet {
			if current, err = incidents.RecordDetection(ctx, transaction, ingestion, event(ingestion, rule, *step.State), []analysis.Evidence{evidence(rule, *step.State, sample)}); err != nil {
				return err
			}
		}
		// An alert that was silent for long goes on in a new incident, which replaces the old one.
		if opened != "" && (step.State == nil || current != opened) {
			if err := incidents.ResolveRecovered(ctx, transaction, ingestion.ProjectID, ingestion.EnvironmentID, opened); err != nil {
				return err
			}
		}
		if step.State == nil {
			return queries.DeleteAlertState(ctx, sqlcstore.DeleteAlertStateParams{RuleID: rule.ID, Service: sample.Service})
		}
		state := step.State
		return queries.UpsertAlertState(ctx, sqlcstore.UpsertAlertStateParams{
			RuleID: rule.ID, Service: sample.Service, Status: state.Status, Since: state.Since, ClearSince: state.ClearSince,
			Value: state.Value, EvaluatedAt: state.EvaluatedAt, IncidentID: pgvalue.OrNil(current),
		})
	})
	if err != nil {
		return fmt.Errorf("save alert %q for %s: %w", rule.Name, sample.Service, err)
	}
	return nil
}

// MarkAlertRulesEvaluated records when the rules last ran, leaving out any that changed meanwhile.
func (store *AlertStore) MarkAlertRulesEvaluated(ctx context.Context, projectID string, rules []alert.Rule, at time.Time) error {
	parameters := sqlcstore.MarkAlertRulesEvaluatedParams{ProjectID: projectID, EvaluatedAt: at}
	for _, rule := range rules {
		parameters.Ids = append(parameters.Ids, rule.ID)
		parameters.UpdatedAts = append(parameters.UpdatedAts, rule.UpdatedAt)
	}
	if err := store.queries.MarkAlertRulesEvaluated(ctx, parameters); err != nil {
		return fmt.Errorf("mark alert rules evaluated: %w", err)
	}
	return nil
}

// event is the occurrence one breached minute adds. The rule's name is the operation, so each rule
// keeps an incident of its own.
func event(ingestion config.IngestionConfig, rule alert.Rule, state alert.State) telemetry.Event {
	severity := "ERROR"
	if rule.Severity == alert.SeverityCritical {
		severity = "FATAL"
	}
	return telemetry.Event{
		ID:        telemetry.DeterministicID(state.EvaluatedAt, "alert-rule", rule.ID, state.Service),
		ProjectID: ingestion.ProjectID, Environment: ingestion.EnvironmentName,
		ServiceName: state.Service, Type: telemetry.EventCustom, Timestamp: state.EvaluatedAt, Severity: severity, Status: "ERROR",
		Operation: rule.Name, ErrorType: incident.AlertErrorType, ErrorMessage: rule.Describe(state.Value),
		Attributes: map[string]any{"detector": "alert_rule"},
	}
}

// evidence keeps the rule's own units: percent, milliseconds, or received telemetry. Its signal type
// tells readers that the baseline is the rule's threshold.
func evidence(rule alert.Rule, state alert.State, sample alert.Sample) analysis.Evidence {
	item := analysis.Evidence{
		SignalType: "alert", EntityType: "service", EntityID: analysis.EntityID("service", state.Service),
		MetricName: rule.Metric, Direction: "increase", ObservedValue: state.Value, BaselineValue: rule.Threshold, ChangeRatio: 1,
		WindowStartedAt: sample.End.Add(-rule.Window()), WindowEndedAt: sample.End, Summary: rule.Describe(state.Value),
	}
	if rule.Metric == alert.MetricNoData {
		item.Direction, item.ObservedValue, item.BaselineValue = "decrease", 0, 1
	}
	if item.BaselineValue > 0 {
		item.ChangeRatio = item.ObservedValue / item.BaselineValue
	}
	return item
}
