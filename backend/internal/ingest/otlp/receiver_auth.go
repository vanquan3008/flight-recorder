package otlp

import (
	"context"
	"crypto/sha256"
	"errors"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/ingest/otlp/normalize"
)

// ErrUnknownEnvironment reports an environment the token's project does not have.
var ErrUnknownEnvironment = errors.New("unknown environment")

// ScopeResolver names where a token's telemetry is stored: the project it belongs to and the
// environment the sender asked for (empty for the project's default).
type ScopeResolver func(ctx context.Context, projectID, environment string) (config.IngestionConfig, error)

type scopeContextKey struct{}

// withScope carries the scope an authorized request resolved to into its export.
func withScope(ctx context.Context, scope config.IngestionConfig) context.Context {
	return context.WithValue(ctx, scopeContextKey{}, scope)
}

func scopeFrom(ctx context.Context) (config.IngestionConfig, bool) {
	scope, scoped := ctx.Value(scopeContextKey{}).(config.IngestionConfig)
	return scope, scoped
}

// WithScopes enables multi-project routing using the ingest token's project and sender's environment.
func (receiver *Receiver) WithScopes(resolve ScopeResolver) *Receiver {
	receiver.scopes = resolve
	return receiver
}

func (receiver *Receiver) normalizerFor(ctx context.Context) *normalize.Normalizer {
	if scope, scoped := scopeFrom(ctx); scoped {
		return normalize.New(scope)
	}
	return receiver.normalizer
}

func (receiver *Receiver) authorizeScope(ctx context.Context, rawKey, environment, client string) (context.Context, error) {
	if receiver.authenticate == nil {
		return ctx, nil
	}

	// 1. Reject throttled clients and recently failed key digests
	if retryAfter, blocked := receiver.guard.throttled(client); blocked {
		return ctx, &throttledError{retryAfter: retryAfter}
	}
	var keyDigest [sha256.Size]byte
	if receiver.guard != nil {
		keyDigest = sha256.Sum256([]byte(rawKey))
		if receiver.guard.knownBadDigest(keyDigest) {
			receiver.guard.failedDigest(client, keyDigest, false)
			return ctx, auth.ErrUnauthorized
		}
	}

	// 2. Authenticate ingest token and check scope
	principal, authError := receiver.authenticate(ctx, rawKey)
	if authError != nil {
		if errors.Is(authError, auth.ErrUnauthorized) {
			receiver.guard.failedDigest(client, keyDigest, true)
		}
		return ctx, authError
	}
	if !principal.HasScope("ingest") {
		receiver.guard.failedDigest(client, keyDigest, false)
		return ctx, auth.ErrUnauthorized
	}

	// 3. Resolve target project/environment ingestion scope
	if receiver.scopes == nil {
		if principal.ProjectID != receiver.projectID {
			receiver.guard.failedDigest(client, keyDigest, false)
			return ctx, auth.ErrUnauthorized
		}
		return ctx, nil
	}
	scope, scopeError := receiver.scopes(ctx, principal.ProjectID, environment)
	if scopeError != nil {
		return ctx, scopeError
	}
	return withScope(ctx, scope), nil
}
