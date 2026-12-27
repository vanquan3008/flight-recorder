package replay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/vanquan3008/tracepilot/internal/application/replay/capture"
	"github.com/vanquan3008/tracepilot/internal/auth"
	replaydomain "github.com/vanquan3008/tracepilot/internal/domain/replay"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

var ErrIncidentNotFound = errors.New("incident not found")

var (
	ErrIdempotencyKey      = errors.New("replay requires a valid Idempotency-Key (1-128 letters, digits, dot, dash, underscore or colon)")
	ErrIdempotencyConflict = errors.New("idempotency key was already used for a different replay command")
	ErrExecutionPending    = errors.New("replay is already started or its outcome is not yet known; inspect execution history")
)

type ExecutionStore interface {
	StartReplayExecution(context.Context, string, string, string, string, string, string, string) (bool, error)
	CompleteReplayExecution(context.Context, string, string, replaydomain.Result) error
	GetReplayExecution(context.Context, string, string, string, string) (replaydomain.Execution, error)
}

type RequestExecutor interface {
	Execute(context.Context, capture.Request) replaydomain.Result
}

type Command struct {
	ProjectID      string
	EnvironmentID  string
	IncidentID     string
	Actor          auth.Actor
	RequestID      string
	IdempotencyKey string
	Request        capture.Request
}

type Outcome struct {
	ID     string              `json:"id"`
	Result replaydomain.Result `json:"result"`
}

type Service struct {
	store    ExecutionStore
	executor RequestExecutor
}

func NewService(store ExecutionStore, executor RequestExecutor) *Service {
	return &Service{store: store, executor: executor}
}

func (service *Service) Run(ctx context.Context, command Command) (Outcome, error) {
	key := command.IdempotencyKey
	if key == "" && (command.Request.Method == "GET" || command.Request.Method == "HEAD") {
		key = command.RequestID
	}
	if !validIdempotencyKey(key) {
		return Outcome{}, ErrIdempotencyKey
	}
	payload, err := json.Marshal(command.Request)
	if err != nil {
		return Outcome{}, err
	}
	digest := sha256.Sum256(payload)
	commandHash := hex.EncodeToString(digest[:])
	executionID := telemetry.DeterministicID(time.Unix(0, 0), "replay-idempotency-v1", command.ProjectID, command.EnvironmentID, command.Actor.Label(), command.IncidentID, key)
	started, startError := service.store.StartReplayExecution(ctx, executionID, command.ProjectID, command.EnvironmentID, command.IncidentID, AuditTarget(command.Request.Target), command.Actor.Label(), commandHash)
	if startError != nil {
		return Outcome{}, startError
	}
	if !started {
		return service.previousOutcome(ctx, command, executionID, commandHash)
	}
	result := service.executor.Execute(ctx, command.Request)
	// Use WithoutCancel so the result is persisted even if the request context
	// has already been cancelled (e.g. the caller disconnected mid-replay).
	completionContext, cancelCompletion := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancelCompletion()
	if completeError := service.store.CompleteReplayExecution(completionContext, executionID, command.ProjectID, result); completeError != nil {
		return Outcome{}, completeError
	}
	return Outcome{ID: executionID, Result: result}, nil
}

func validIdempotencyKey(key string) bool {
	if len(key) < 1 || len(key) > 128 {
		return false
	}
	for _, c := range key {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_' || c == ':') {
			return false
		}
	}
	return true
}

func (service *Service) previousOutcome(ctx context.Context, command Command, id, hash string) (Outcome, error) {
	execution, err := service.store.GetReplayExecution(ctx, command.ProjectID, command.EnvironmentID, command.IncidentID, id)
	if err != nil {
		return Outcome{}, err
	}
	if execution.ID == "" {
		return Outcome{}, ErrIncidentNotFound
	}
	if execution.CommandHash != hash {
		return Outcome{}, ErrIdempotencyConflict
	}
	if execution.Status == "started" {
		return Outcome{}, ErrExecutionPending
	}
	var result replaydomain.Result
	if len(execution.Comparison) > 0 {
		if err := json.Unmarshal(execution.Comparison, &result); err != nil {
			return Outcome{}, err
		}
	}
	result.Target, result.Status = execution.Target, execution.Status
	if execution.HTTPStatus != nil {
		result.HTTPStatus = *execution.HTTPStatus
	}
	if execution.DurationNS != nil {
		result.Duration = time.Duration(*execution.DurationNS)
	}
	return Outcome{ID: execution.ID, Result: result}, nil
}
