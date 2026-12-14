package replay

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/auth"

	"github.com/vanquan3008/tracepilot/internal/application/replay/capture"
	replaydomain "github.com/vanquan3008/tracepilot/internal/domain/replay"
)

type serviceStore struct {
	started       bool
	completed     replaydomain.Result
	execution     replaydomain.Execution
	completeError error
}

func (store *serviceStore) StartReplayExecution(_ context.Context, id, _, _, incident, target, actor, hash string) (bool, error) {
	if !store.started || store.execution.ID != "" {
		return false, nil
	}
	store.execution = replaydomain.Execution{ID: id, IncidentID: incident, Target: target, CreatedBy: actor, CommandHash: hash, Status: "started"}
	return true, nil
}

func (store *serviceStore) CompleteReplayExecution(_ context.Context, _, _ string, result replaydomain.Result) error {
	if store.completeError != nil {
		return store.completeError
	}
	store.completed = result
	store.execution.Status = result.Status
	store.execution.Comparison, _ = json.Marshal(result)
	return nil
}

func (store *serviceStore) GetReplayExecution(context.Context, string, string, string, string) (replaydomain.Execution, error) {
	return store.execution, nil
}

type serviceExecutor struct {
	result replaydomain.Result
	calls  *int
}

func (executor serviceExecutor) Execute(context.Context, capture.Request) replaydomain.Result {
	if executor.calls != nil {
		(*executor.calls)++
	}
	return executor.result
}

func TestServiceRunsAndRecordsReplay(t *testing.T) {
	store := &serviceStore{started: true}
	want := replaydomain.Result{Status: "succeeded", HTTPStatus: 200}
	outcome, runError := NewService(store, serviceExecutor{result: want}).Run(context.Background(), Command{
		ProjectID: "project", EnvironmentID: "environment", IncidentID: "incident", Actor: auth.Actor{UserID: "key"}, RequestID: "request", IdempotencyKey: "attempt-1",
		Request: capture.Request{Target: "https://example.test/path?secret=value"},
	})
	if runError != nil || outcome.ID == "" || outcome.Result.Status != want.Status || store.completed.Status != want.Status {
		t.Fatalf("outcome=%+v completed=%+v error=%v", outcome, store.completed, runError)
	}
}

func TestServiceRejectsUnknownIncident(t *testing.T) {
	_, runError := NewService(&serviceStore{}, serviceExecutor{}).Run(context.Background(), Command{IdempotencyKey: "attempt-1"})
	if !errors.Is(runError, ErrIncidentNotFound) {
		t.Fatalf("error=%v", runError)
	}
}

func TestReplayRetryReturnsPriorOutcomeWithoutRepeatingSideEffect(t *testing.T) {
	store, calls := &serviceStore{started: true}, 0
	service := NewService(store, serviceExecutor{result: replaydomain.Result{Status: "succeeded", HTTPStatus: 200}, calls: &calls})
	command := Command{ProjectID: "project", EnvironmentID: "env", IncidentID: "incident", Actor: auth.Actor{UserID: "user"}, IdempotencyKey: "stable-key", Request: capture.Request{Method: "POST", Target: "https://example.test/charge"}}
	first, err := service.Run(context.Background(), command)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Run(context.Background(), command)
	if err != nil || first.ID != second.ID || calls != 1 || second.Result.HTTPStatus != 200 {
		t.Fatalf("replayed side effect: first=%+v second=%+v calls=%d err=%v", first, second, calls, err)
	}
	command.Request.Target = "https://example.test/refund"
	if _, err := service.Run(context.Background(), command); !errors.Is(err, ErrIdempotencyConflict) || calls != 1 {
		t.Fatalf("changed payload reused key: calls=%d err=%v", calls, err)
	}
	store.execution.Status = "started"
	command.Request.Target = "https://example.test/charge"
	if _, err := service.Run(context.Background(), command); !errors.Is(err, ErrExecutionPending) || calls != 1 {
		t.Fatalf("ambiguous outcome was dispatched again: calls=%d err=%v", calls, err)
	}
}

func TestReplayMutationRequiresCallerKey(t *testing.T) {
	_, err := NewService(&serviceStore{started: true}, serviceExecutor{}).Run(context.Background(), Command{RequestID: "generated-request-id", Request: capture.Request{Method: "POST"}})
	if !errors.Is(err, ErrIdempotencyKey) {
		t.Fatalf("mutation accepted without a stable key: %v", err)
	}
}

func TestReplayDoesNotRedispatchAfterOutcomePersistenceFails(t *testing.T) {
	store, calls := &serviceStore{started: true, completeError: errors.New("database unavailable after action")}, 0
	service := NewService(store, serviceExecutor{result: replaydomain.Result{Status: "succeeded"}, calls: &calls})
	command := Command{IdempotencyKey: "ambiguous", Request: capture.Request{Method: "POST", Target: "https://example.test/charge"}}
	if _, err := service.Run(context.Background(), command); !errors.Is(err, store.completeError) {
		t.Fatalf("missing failure: %v", err)
	}
	if _, err := service.Run(context.Background(), command); !errors.Is(err, ErrExecutionPending) || calls != 1 {
		t.Fatalf("uncertain action repeated: calls=%d err=%v", calls, err)
	}
}
