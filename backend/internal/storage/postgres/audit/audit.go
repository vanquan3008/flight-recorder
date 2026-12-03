// Package audit appends control-plane audit entries. Every store that changes administrative
// state records its entry through Record, in the transaction of the change, so the change and
// its entry commit or roll back together.
package audit

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

// Entry is one change: who made it (Actor, and the request origin taken from the context), what
// it changed (Action on TargetType/TargetID) and how (Detail). Detail must never hold secrets.
type Entry struct {
	ProjectID  string
	Actor      auth.Actor
	Action     string
	TargetType string
	TargetID   string
	Detail     map[string]any
}

// Record appends entry through queries, which must be bound to the change's transaction.
func Record(ctx context.Context, queries *sqlcstore.Queries, entry Entry) error {
	if entry.Detail == nil {
		entry.Detail = map[string]any{}
	}
	detail, err := json.Marshal(entry.Detail)
	if err != nil {
		return fmt.Errorf("encode audit detail: %w", err)
	}
	id, err := newID()
	if err != nil {
		return err
	}
	origin := auth.OriginFrom(ctx)
	if err := queries.InsertAuditEvent(ctx, sqlcstore.InsertAuditEventParams{
		ID: id, ProjectID: pgvalue.OrNil(entry.ProjectID), ActorUserID: pgvalue.OrNil(entry.Actor.UserID),
		Action: entry.Action, TargetType: entry.TargetType, TargetID: entry.TargetID, Detail: detail,
		RequestID: pgvalue.OrNil(origin.RequestID), ClientIP: pgvalue.OrNil(origin.ClientIP), UserAgent: pgvalue.OrNil(origin.UserAgent),
	}); err != nil {
		return fmt.Errorf("record audit event: %w", err)
	}
	return nil
}

// newID returns a time-ordered UUID, so entries sort by when they were written.
func newID() (string, error) {
	var entropy [16]byte
	if _, err := rand.Read(entropy[:]); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return telemetry.DeterministicID(time.Now().UTC(), string(entropy[:])), nil
}
