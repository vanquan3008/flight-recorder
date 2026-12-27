// Package alerts stores alert rules and the state of the alerts they raise.
package alerts

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vanquan3008/tracepilot/internal/domain/alert"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// nameUniqueConstraint matches the unique constraint on (project_id, environment_id, name).
const nameUniqueConstraint = "alert_rules_name_key"

type AlertStore struct {
	pool    *pgxpool.Pool
	queries *sqlcstore.Queries
}

func New(pool *pgxpool.Pool) *AlertStore {
	return &AlertStore{pool: pool, queries: sqlcstore.New(pool)}
}

// ListAlertRules returns one page of an environment's rules, newest first, with their alerts.
func (store *AlertStore) ListAlertRules(ctx context.Context, projectID, environmentID string, limit int, before time.Time, cursorID string) ([]alert.Rule, error) {
	rows, err := store.queries.ListAlertRules(ctx, sqlcstore.ListAlertRulesParams{
		ProjectID: projectID, EnvironmentID: environmentID,
		Before: pgvalue.TimeOrNil(before), CursorID: pgvalue.OrNil(cursorID), RowLimit: pgvalue.PageLimit(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list alert rules: %w", err)
	}
	return withStates(ctx, store.queries, rows)
}

// EnabledAlertRules returns every rule of an environment that must be evaluated, with its alerts.
func (store *AlertStore) EnabledAlertRules(ctx context.Context, projectID, environmentID string) ([]alert.Rule, error) {
	rows, err := store.queries.ListEnabledAlertRules(ctx, sqlcstore.ListEnabledAlertRulesParams{ProjectID: projectID, EnvironmentID: environmentID})
	if err != nil {
		return nil, fmt.Errorf("list enabled alert rules: %w", err)
	}
	return withStates(ctx, store.queries, rows)
}

func withStates(ctx context.Context, queries *sqlcstore.Queries, rows []sqlcstore.AlertRule) ([]alert.Rule, error) {
	rules := make([]alert.Rule, len(rows))
	if len(rows) == 0 {
		return rules, nil
	}
	ids, position := make([]string, len(rows)), make(map[string]int, len(rows))
	for index, row := range rows {
		rules[index], ids[index], position[row.ID] = ruleFrom(row), row.ID, index
	}
	states, err := queries.ListAlertStates(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list alert states: %w", err)
	}
	for _, state := range states {
		rule := &rules[position[state.RuleID]]
		rule.Alerts = append(rule.Alerts, alert.State{
			Service: state.Service, Status: state.Status, Since: state.Since, ClearSince: state.ClearSince,
			Value: state.Value, EvaluatedAt: state.EvaluatedAt, IncidentID: pgvalue.StringOrEmpty(state.IncidentID),
		})
	}
	return rules, nil
}

func ruleFrom(row sqlcstore.AlertRule) alert.Rule {
	return alert.Rule{
		ID: row.ID, Definition: definitionFrom(row), Enabled: row.Enabled, SnoozedUntil: row.SnoozedUntil,
		EvaluatedAt: row.EvaluatedAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, Alerts: []alert.State{},
	}
}

func definitionFrom(row sqlcstore.AlertRule) alert.Definition {
	return alert.Definition{
		Name: row.Name, Service: row.Service, Metric: row.Metric, Threshold: row.Threshold,
		WindowMinutes: int(row.WindowMinutes), ForMinutes: int(row.ForMinutes), MinRequests: int(row.MinRequests), Severity: row.Severity,
	}
}

func (store *AlertStore) inTransaction(ctx context.Context, work func(*sqlcstore.Queries) error) error {
	return pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		return work(store.queries.WithTx(transaction))
	})
}

// changeError maps a failed change to the domain errors the API answers.
func changeError(operation string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return alert.ErrRuleNotFound
	case pgvalue.IsUniqueViolationOf(err, nameUniqueConstraint):
		return alert.ErrNameExists
	}
	return fmt.Errorf("%s: %w", operation, err)
}
