package issues_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/issue"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestIssueLifecycleThroughTheStoreIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	ctx := context.Background()
	failedAt := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	failure := pgtest.FailingSpan(scope, failedAt, "1111111111111111", "payment declined")
	failure.ServiceVersion = "1.0.0"
	if err := database.RecordFailures(ctx, scope, []telemetry.Event{failure}); err != nil {
		t.Fatal(err)
	}
	listed, err := database.ListIssues(ctx, scope.ProjectID, issue.Filter{EnvironmentID: scope.EnvironmentID, Status: issue.StatusUnresolved, Limit: 10})
	if err != nil || len(listed) != 1 || listed[0].FirstRelease != "1.0.0" || listed[0].OccurrenceCount != 1 {
		t.Fatalf("issues = %+v, err = %v", listed, err)
	}
	id := listed[0].ID
	if other, err := database.GetIssue(ctx, scope.ProjectID, telemetry.DeterministicID(failedAt, "other-environment"), id); err != nil || other.ID != "" {
		t.Fatalf("issue = %+v, err = %v, want none outside its environment", other, err)
	}

	if _, err := database.UpdateIssueStatus(ctx, scope.ProjectID, scope.EnvironmentID, id, issue.StatusRegressed); !errors.Is(err, issue.ErrInvalidTransition) {
		t.Fatalf("err = %v, want users unable to mark an issue regressed", err)
	}
	resolved, err := database.UpdateIssueStatus(ctx, scope.ProjectID, scope.EnvironmentID, id, issue.StatusResolved)
	if err != nil || resolved.Status != issue.StatusResolved || resolved.ResolvedAt == nil {
		t.Fatalf("resolved = %+v, err = %v", resolved, err)
	}

	again := pgtest.FailingSpan(scope, time.Now().UTC().Add(time.Minute), "2222222222222222", "payment declined")
	again.ServiceVersion = "1.1.0"
	if err := database.RecordFailures(ctx, scope, []telemetry.Event{again}); err != nil {
		t.Fatal(err)
	}
	regressed, err := database.GetIssue(ctx, scope.ProjectID, scope.EnvironmentID, id)
	if err != nil || regressed.Status != issue.StatusRegressed || regressed.RegressedAt == nil || regressed.LastRelease != "1.1.0" {
		t.Fatalf("issue = %+v, err = %v, want it regressed in 1.1.0", regressed, err)
	}

	reopened, err := database.UpdateIssueStatus(ctx, scope.ProjectID, scope.EnvironmentID, id, issue.StatusIgnored)
	if err != nil || reopened.Status != issue.StatusIgnored || reopened.ResolvedAt != nil {
		t.Fatalf("ignored = %+v, err = %v", reopened, err)
	}
	if _, err := database.UpdateIssueStatus(ctx, scope.ProjectID, scope.EnvironmentID, telemetry.DeterministicID(failedAt, "missing"), issue.StatusResolved); !errors.Is(err, issue.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
}
