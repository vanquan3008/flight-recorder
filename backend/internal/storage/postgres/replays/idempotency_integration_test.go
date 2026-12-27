package replays_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	application "github.com/vanquan3008/tracepilot/internal/application/replay"
	"github.com/vanquan3008/tracepilot/internal/application/replay/capture"
	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/incident"
	replaydomain "github.com/vanquan3008/tracepilot/internal/domain/replay"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

type blockingExecutor struct {
	calls           atomic.Int32
	started, resume chan struct{}
}

func (e *blockingExecutor) Execute(context.Context, capture.Request) replaydomain.Result {
	e.calls.Add(1)
	close(e.started)
	<-e.resume
	return replaydomain.Result{Status: "succeeded", HTTPStatus: 201}
}

func TestReplayClaimFencesReplicasAndSurvivesServiceRestartIntegration(t *testing.T) {
	db, scope := pgtest.NewScope(t)
	ctx := context.Background()
	if err := db.RecordFailures(ctx, scope, []telemetry.Event{pgtest.FailingSpan(scope, time.Now().UTC(), "1111111111111111", "replay fixture")}); err != nil {
		t.Fatal(err)
	}
	incidents, err := db.ListIncidents(ctx, scope.ProjectID, incident.Filter{EnvironmentID: scope.EnvironmentID, Limit: 1})
	if err != nil || len(incidents) != 1 {
		t.Fatalf("incident fixture: %v %v", incidents, err)
	}
	executor := &blockingExecutor{started: make(chan struct{}), resume: make(chan struct{})}
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(executor.resume) }) })
	a, b := application.NewService(db, executor), application.NewService(db, executor)
	command := application.Command{ProjectID: scope.ProjectID, EnvironmentID: scope.EnvironmentID, IncidentID: incidents[0].ID, Actor: auth.Actor{UserID: "operator"}, IdempotencyKey: "one-charge", Request: capture.Request{Method: "POST", Target: "https://example.test/charge"}}
	done := make(chan error, 1)
	go func() { _, err := a.Run(ctx, command); done <- err }()
	select {
	case <-executor.started:
	case <-time.After(5 * time.Second):
		t.Fatal("first replay did not dispatch")
	}
	_, secondError := b.Run(ctx, command)
	release.Do(func() { close(executor.resume) })
	firstError := <-done
	if firstError != nil || !errors.Is(secondError, application.ErrExecutionPending) {
		t.Fatalf("claims: first=%v second=%v", firstError, secondError)
	}
	// A new service instance must recover the completed outcome from PostgreSQL, not dispatch again.
	outcome, err := application.NewService(db, executor).Run(ctx, command)
	if err != nil || outcome.Result.HTTPStatus != 201 || executor.calls.Load() != 1 {
		t.Fatalf("restart repeated action: %+v calls=%d err=%v", outcome, executor.calls.Load(), err)
	}
	command.Request.Body = []byte(`{"amount":999}`)
	if _, err := b.Run(ctx, command); !errors.Is(err, application.ErrIdempotencyConflict) {
		t.Fatalf("changed command accepted: %v", err)
	}
}
