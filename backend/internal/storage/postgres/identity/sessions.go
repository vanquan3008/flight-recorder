package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/auth"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// CreateSession starts a refresh session for a user and returns its opaque token, which the caller
// sets as an HttpOnly cookie. Only the token's digest is stored.
func (store *IdentityStore) CreateSession(ctx context.Context, userID, userAgent string, lifetime time.Duration) (string, auth.Session, error) {
	token, tokenError := newToken()
	if tokenError != nil {
		return "", auth.Session{}, tokenError
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	maximum := now.Add(refreshLifetime(lifetime))
	session := auth.Session{UserID: userID, ExpiresAt: refreshExpiry(now, maximum, lifetime)}
	if createError := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		if insertError := queries.InsertSession(ctx, sqlcstore.InsertSessionParams{
			TokenHash: hashToken(token), UserID: userID, CreatedAt: now,
			ExpiresAt: session.ExpiresAt, MaxExpiresAt: maximum, UserAgent: auth.CleanUserAgent(userAgent, maxSessionUserAgentBytes),
		}); insertError != nil {
			return insertError
		}
		return recordAudit(ctx, queries, "", auth.Actor{UserID: userID}, "session.started", "user", userID, nil)
	}); createError != nil {
		return "", auth.Session{}, fmt.Errorf("create session: %w", createError)
	}
	// Expired sessions are only dead weight; clear them as new ones arrive.
	_, _ = store.queries.DeleteExpiredSessions(ctx)
	return token, session, nil
}

// RecordSignInDenied notes a refused sign-in in the platform trail. userID is empty when the address
// belongs to no account. The address itself is left out: people type passwords into that field. reason
// tells a wrong password from a right password followed by a wrong second step.
func (store *IdentityStore) RecordSignInDenied(ctx context.Context, userID, reason string) error {
	target := userID
	if target == "" {
		target = "unknown"
	}
	return recordAudit(ctx, store.queries, "", auth.Actor{}, "session.denied", "user", target, map[string]any{"reason": reason})
}

// RefreshSession trades a refresh token for a new one and returns the user it belongs to. The old
// token stops working, so a stolen copy is good for one use at most, and one that is replayed after
// the owner refreshed is simply refused. A disabled account's session, or one past its idle or
// absolute lifetime, is not found.
// prepare must finish response construction before rotation invalidates the old token.
// A failed preparation leaves the token usable; a lost successful HTTP response still requires sign-in.
func (store *IdentityStore) RefreshSession(ctx context.Context, token string, lifetime time.Duration, prepare func(auth.User) error) (string, auth.User, auth.Session, error) {
	if token == "" {
		return "", auth.User{}, auth.Session{}, auth.ErrSessionNotFound
	}
	digest := hashToken(token)
	row, queryError := store.queries.GetSessionUser(ctx, digest)
	if errors.Is(queryError, pgx.ErrNoRows) {
		return "", auth.User{}, auth.Session{}, auth.ErrSessionNotFound
	}
	if queryError != nil {
		return "", auth.User{}, auth.Session{}, fmt.Errorf("find session: %w", queryError)
	}
	user := userFrom(row.User)
	if prepare != nil {
		if err := prepare(user); err != nil {
			return "", auth.User{}, auth.Session{}, err
		}
	}
	next, tokenError := newToken()
	if tokenError != nil {
		return "", auth.User{}, auth.Session{}, tokenError
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	expires := refreshExpiry(now, row.MaxExpiresAt, lifetime)
	rotated, rotateError := store.queries.RotateSession(ctx, sqlcstore.RotateSessionParams{
		NewTokenHash: hashToken(next), LastSeenAt: now, ExpiresAt: expires, OldTokenHash: digest,
	})
	if rotateError != nil {
		return "", auth.User{}, auth.Session{}, fmt.Errorf("rotate session: %w", rotateError)
	}
	if rotated == 0 {
		// Another request refreshed the same token first.
		return "", auth.User{}, auth.Session{}, auth.ErrSessionNotFound
	}
	return next, user, auth.Session{UserID: user.ID, ExpiresAt: expires}, nil
}

func refreshLifetime(lifetime time.Duration) time.Duration {
	if lifetime <= 0 {
		return sessionMaxTTL
	}
	return lifetime
}

func refreshExpiry(now, maximum time.Time, lifetime time.Duration) time.Time {
	expires := now.Add(min(sessionIdleTTL, refreshLifetime(lifetime)))
	if maximum.Before(expires) {
		return maximum
	}
	return expires
}

// RevokeSession ends one session; an unknown token is not an error.
func (store *IdentityStore) RevokeSession(ctx context.Context, token string) error {
	if deleteError := store.queries.DeleteSession(ctx, hashToken(token)); deleteError != nil {
		return fmt.Errorf("revoke session: %w", deleteError)
	}
	return nil
}
