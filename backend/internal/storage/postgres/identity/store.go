// Package identity stores accounts, sessions, projects and membership, and
// the audit trail of changes to them.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/audit"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

const (
	// A refresh session ends after sessionIdleTTL without a refresh, and never lasts past sessionMaxTTL.
	sessionIdleTTL = 7 * 24 * time.Hour
	sessionMaxTTL  = 30 * 24 * time.Hour

	singlePlatformAdminIndex = "users_single_platform_admin"
)

type IdentityStore struct {
	pool    *pgxpool.Pool
	queries *sqlcstore.Queries
}

func New(pool *pgxpool.Pool) *IdentityStore {
	return &IdentityStore{pool: pool, queries: sqlcstore.New(pool)}
}

func newID() string {
	var entropy [16]byte
	if _, readError := rand.Read(entropy[:]); readError != nil {
		panic(fmt.Sprintf("read random bytes: %v", readError))
	}
	return telemetry.DeterministicID(time.Now().UTC(), string(entropy[:]))
}

func newToken() (string, error) {
	return auth.RandomToken(32)
}

func hashToken(token string) []byte {
	digest := sha256.Sum256([]byte(token))
	return digest[:]
}

func userFrom(row sqlcstore.User) auth.User {
	return auth.User{
		ID: row.ID, Email: row.Email, DisplayName: row.DisplayName, PlatformAdmin: row.PlatformAdmin,
		MustChangePassword: row.MustChangePassword, DisabledAt: row.DisabledAt, CreatedAt: row.CreatedAt, LastLoginAt: row.LastLoginAt,
		TokensValidAfter: row.TokensValidAfter,
	}
}

func projectFrom(row sqlcstore.Project) auth.Project {
	return auth.Project{ID: row.ID, Slug: row.Slug, Name: row.Name, CreatedAt: row.CreatedAt}
}

func environmentFrom(row sqlcstore.Environment) auth.Environment {
	return auth.Environment{ID: row.ID, ProjectID: row.ProjectID, Name: row.Name, CreatedAt: row.CreatedAt}
}

// recordAudit appends a control-plane change in the caller's transaction, so the change and its
// entry commit together.
func recordAudit(ctx context.Context, queries *sqlcstore.Queries, projectID string, actor auth.Actor, action, targetType, targetID string, detail map[string]any) error {
	return audit.Record(ctx, queries, audit.Entry{
		ProjectID: projectID, Actor: actor, Action: action, TargetType: targetType, TargetID: targetID, Detail: detail,
	})
}

// inTransaction runs work under one transaction with queries bound to it.
func (store *IdentityStore) inTransaction(ctx context.Context, work func(*sqlcstore.Queries) error) error {
	return pgx.BeginFunc(ctx, store.pool, func(transaction pgx.Tx) error {
		return work(store.queries.WithTx(transaction))
	})
}
