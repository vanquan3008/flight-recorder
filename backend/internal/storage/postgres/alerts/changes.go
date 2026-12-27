package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/audit"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// Every change below commits together with its audit entry.

func (store *AlertStore) CreateAlertRule(ctx context.Context, projectID, environmentID string, actor auth.Actor, definition alert.Definition, enabled bool) (alert.Rule, error) {
	definition = definition.Normalize()
	if err := definition.Validate(); err != nil {
		return alert.Rule{}, err
	}
	id, err := telemetry.NewUUID()
	if err != nil {
		return alert.Rule{}, err
	}
	var created sqlcstore.AlertRule
	err = store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		if _, err := queries.LockAlertRuleEnvironment(ctx, sqlcstore.LockAlertRuleEnvironmentParams{ProjectID: projectID, EnvironmentID: environmentID}); err != nil {
			return err
		}
		count, err := queries.CountAlertRules(ctx, sqlcstore.CountAlertRulesParams{ProjectID: projectID, EnvironmentID: environmentID})
		if err != nil {
			return err
		}
		if count >= alert.MaxRulesPerEnvironment {
			return alert.ErrTooManyRules
		}
		created, err = queries.InsertAlertRule(ctx, sqlcstore.InsertAlertRuleParams{
			ID: id, ProjectID: projectID, EnvironmentID: environmentID, Name: definition.Name, Service: definition.Service,
			Metric: definition.Metric, Threshold: definition.Threshold, WindowMinutes: int32(definition.WindowMinutes),
			ForMinutes: int32(definition.ForMinutes), MinRequests: int32(definition.MinRequests), Severity: definition.Severity, Enabled: enabled,
		})
		if err != nil {
			return err
		}
		return record(ctx, queries, projectID, actor, "alert_rule.created", id, map[string]any{
			"environment_id": environmentID, "definition": definition, "enabled": enabled,
		})
	})
	if errors.Is(err, alert.ErrTooManyRules) {
		return alert.Rule{}, err
	}
	if err != nil {
		return alert.Rule{}, changeError("create alert rule", err)
	}
	return ruleFrom(created), nil
}

// UpdateAlertRule replaces a definition. A new condition, or turning the rule off, ends its alerts:
// they were raised by a condition that is no longer checked. Their incidents stay as they are. A nil
// enabled keeps the current setting.
func (store *AlertStore) UpdateAlertRule(ctx context.Context, projectID, environmentID, ruleID string, actor auth.Actor, definition alert.Definition, enabled *bool) (alert.Rule, error) {
	definition = definition.Normalize()
	if err := definition.Validate(); err != nil {
		return alert.Rule{}, err
	}
	var updated alert.Rule
	err := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		before, err := queries.LockAlertRule(ctx, sqlcstore.LockAlertRuleParams{ProjectID: projectID, EnvironmentID: environmentID, ID: ruleID})
		if err != nil {
			return err
		}
		previous, on := definitionFrom(before), before.Enabled
		if enabled != nil {
			on = *enabled
		}
		restarted := !previous.SameCondition(definition) || on != before.Enabled
		row, err := queries.UpdateAlertRule(ctx, sqlcstore.UpdateAlertRuleParams{
			ProjectID: projectID, EnvironmentID: environmentID, ID: ruleID, Name: definition.Name, Service: definition.Service,
			Metric: definition.Metric, Threshold: definition.Threshold, WindowMinutes: int32(definition.WindowMinutes),
			ForMinutes: int32(definition.ForMinutes), MinRequests: int32(definition.MinRequests), Severity: definition.Severity,
			Enabled: on, Restarted: restarted,
		})
		if err != nil {
			return err
		}
		if restarted {
			if err := queries.DeleteAlertStates(ctx, ruleID); err != nil {
				return err
			}
		}
		if updated, err = loadRule(ctx, queries, row); err != nil {
			return err
		}
		if previous == definition && on == before.Enabled {
			return nil // Nothing changed, so there is nothing to audit.
		}
		return record(ctx, queries, projectID, actor, "alert_rule.updated", ruleID, map[string]any{
			"before": map[string]any{"definition": previous, "enabled": before.Enabled},
			"after":  map[string]any{"definition": definition, "enabled": on},
		})
	})
	return updated, changeError("update alert rule", err)
}

// SnoozeAlertRule keeps a rule quiet until the given time. A zero time wakes it.
func (store *AlertStore) SnoozeAlertRule(ctx context.Context, projectID, environmentID, ruleID string, actor auth.Actor, until time.Time) (alert.Rule, error) {
	var end *time.Time
	if !until.IsZero() {
		end = &until
	}
	var snoozed alert.Rule
	err := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		row, err := queries.SnoozeAlertRule(ctx, sqlcstore.SnoozeAlertRuleParams{ProjectID: projectID, EnvironmentID: environmentID, ID: ruleID, SnoozedUntil: end})
		if err != nil {
			return err
		}
		if snoozed, err = loadRule(ctx, queries, row); err != nil {
			return err
		}
		return record(ctx, queries, projectID, actor, "alert_rule.snoozed", ruleID, map[string]any{"name": row.Name, "until": end})
	})
	return snoozed, changeError("snooze alert rule", err)
}

// DeleteAlertRule removes a rule and its alerts. The incidents it opened stay.
func (store *AlertStore) DeleteAlertRule(ctx context.Context, projectID, environmentID, ruleID string, actor auth.Actor) error {
	return changeError("delete alert rule", store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		before, err := queries.LockAlertRule(ctx, sqlcstore.LockAlertRuleParams{ProjectID: projectID, EnvironmentID: environmentID, ID: ruleID})
		if err != nil {
			return err
		}
		if _, err := queries.DeleteAlertRule(ctx, sqlcstore.DeleteAlertRuleParams{ProjectID: projectID, EnvironmentID: environmentID, ID: ruleID}); err != nil {
			return err
		}
		return record(ctx, queries, projectID, actor, "alert_rule.deleted", ruleID, map[string]any{
			"environment_id": environmentID, "definition": definitionFrom(before),
		})
	}))
}

func loadRule(ctx context.Context, queries *sqlcstore.Queries, row sqlcstore.AlertRule) (alert.Rule, error) {
	rules, err := withStates(ctx, queries, []sqlcstore.AlertRule{row})
	if err != nil {
		return alert.Rule{}, fmt.Errorf("load alert rule: %w", err)
	}
	return rules[0], nil
}

func record(ctx context.Context, queries *sqlcstore.Queries, projectID string, actor auth.Actor, action, ruleID string, detail map[string]any) error {
	return audit.Record(ctx, queries, audit.Entry{
		ProjectID: projectID, Actor: actor, Action: action, TargetType: "alert_rule", TargetID: ruleID, Detail: detail,
	})
}
