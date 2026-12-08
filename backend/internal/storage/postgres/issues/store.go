// Package issues reads issues and applies the status changes users make. Ingest writes them in
// the incidents package, inside the transaction that records occurrences.
package issues

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vanquan3008/tracepilot/internal/domain/issue"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

type IssueStore struct {
	pool    *pgxpool.Pool
	queries *sqlcstore.Queries
}

func New(pool *pgxpool.Pool) *IssueStore {
	return &IssueStore{pool: pool, queries: sqlcstore.New(pool)}
}

func (store *IssueStore) ListIssues(ctx context.Context, projectID string, filter issue.Filter) ([]issue.Issue, error) {
	rows, queryError := store.queries.ListIssues(ctx, sqlcstore.ListIssuesParams{
		ProjectID: projectID, EnvironmentID: filter.EnvironmentID,
		Service: pgvalue.OrNil(filter.Service), Status: pgvalue.OrNil(filter.Status),
		Before: pgvalue.TimeOrNil(filter.Before), CursorID: pgvalue.OrNil(filter.CursorID), RowLimit: pgvalue.PageLimit(filter.Limit),
	})
	if queryError != nil {
		return nil, fmt.Errorf("list issues: %w", queryError)
	}
	issues := make([]issue.Issue, 0, len(rows))
	for _, row := range rows {
		issues = append(issues, issueRecord(sqlcstore.GetIssueRow(row)))
	}
	return issues, nil
}

// GetIssue returns a zero Issue when it is not in the project and environment.
func (store *IssueStore) GetIssue(ctx context.Context, projectID, environmentID, issueID string) (issue.Issue, error) {
	row, queryError := store.queries.GetIssue(ctx, sqlcstore.GetIssueParams{ProjectID: projectID, EnvironmentID: environmentID, ID: issueID})
	if errors.Is(queryError, pgx.ErrNoRows) {
		return issue.Issue{}, nil
	}
	if queryError != nil {
		return issue.Issue{}, fmt.Errorf("get issue: %w", queryError)
	}
	return issueRecord(row), nil
}

// UpdateIssueStatus applies an allowed transition. The row lock orders it against ingest, which
// may mark the same issue REGRESSED.
func (store *IssueStore) UpdateIssueStatus(ctx context.Context, projectID, environmentID, issueID, status string) (issue.Issue, error) {
	updateError := pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		queries := store.queries.WithTx(transaction)
		previous, lockError := queries.LockIssueStatus(ctx, sqlcstore.LockIssueStatusParams{ProjectID: projectID, EnvironmentID: environmentID, ID: issueID})
		if errors.Is(lockError, pgx.ErrNoRows) {
			return issue.ErrNotFound
		}
		if lockError != nil {
			return fmt.Errorf("load issue status: %w", lockError)
		}
		if !issue.CanTransition(previous, status) {
			return issue.ErrInvalidTransition
		}
		return queries.SetIssueStatus(ctx, sqlcstore.SetIssueStatusParams{
			ProjectID: projectID, EnvironmentID: environmentID, ID: issueID, Status: status, ChangedAt: time.Now().UTC(),
		})
	})
	if updateError != nil {
		return issue.Issue{}, fmt.Errorf("update issue status: %w", updateError)
	}
	return store.GetIssue(ctx, projectID, environmentID, issueID)
}

func issueRecord(row sqlcstore.GetIssueRow) issue.Issue {
	return issue.Issue{
		ID: row.ID, Fingerprint: row.Fingerprint, PrimaryService: row.PrimaryService, Title: row.Title,
		ErrorType: row.ErrorType, ErrorMessage: row.ErrorMessage, Status: row.Status,
		FirstSeenAt: row.FirstSeenAt, LastSeenAt: row.LastSeenAt, OccurrenceCount: row.OccurrenceCount,
		FirstRelease: row.FirstRelease, LastRelease: row.LastRelease, ResolvedAt: row.ResolvedAt, RegressedAt: row.RegressedAt,
	}
}
