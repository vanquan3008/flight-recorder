package identity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vanquan3008/tracepilot/internal/xslices"

	"github.com/jackc/pgx/v5"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/pgvalue"
	sqlcstore "github.com/vanquan3008/tracepilot/internal/storage/postgres/sqlc"
)

func ingestTokenFrom(row sqlcstore.IngestToken) auth.IngestToken {
	return auth.IngestToken{ID: row.ID, ProjectID: row.ProjectID, Name: row.Name, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, RevokedAt: row.RevokedAt,
		LastUsedAt: row.LastUsedAt, ReplacedBy: pgvalue.StringOrEmpty(row.ReplacedBy)}
}

// CreateIngestToken records a telemetry sender's credential and has sign produce its JWT. The JWT is
// returned to the caller once and not stored: the row is what lets an owner list and revoke it.
func (store *IdentityStore) CreateIngestToken(ctx context.Context, projectID string, actor auth.Actor, params auth.CreateIngestTokenParams, sign func(tokenID string, expiresAt time.Time) (string, error)) (auth.IssuedIngestToken, error) {
	params, validationError := auth.NormalizeCreateIngestTokenParams(params, time.Now().UTC())
	if validationError != nil {
		return auth.IssuedIngestToken{}, validationError
	}
	var issued auth.IssuedIngestToken
	createError := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		row, insertError := queries.InsertIngestToken(ctx, sqlcstore.InsertIngestTokenParams{
			ID: newID(), ProjectID: projectID, Name: params.Name, CreatedBy: pgvalue.OrNil(actor.UserID), ExpiresAt: params.ExpiresAt,
		})
		if pgvalue.IsUniqueViolation(insertError) {
			return auth.ErrIngestTokenExists
		}
		if insertError != nil {
			return insertError
		}
		issued.Token = ingestTokenFrom(row)
		jwt, signError := sign(row.ID, row.ExpiresAt)
		if signError != nil {
			return signError
		}
		issued.JWT = jwt
		return recordAudit(ctx, queries, projectID, actor, "ingest_token.created", "ingest_token", row.ID, map[string]any{"name": row.Name, "expires_at": row.ExpiresAt})
	})
	if createError != nil {
		return auth.IssuedIngestToken{}, fmt.Errorf("create ingest token: %w", createError)
	}
	return issued, nil
}

func (store *IdentityStore) ListIngestTokens(ctx context.Context, projectID string, filter auth.IngestTokenFilter) ([]auth.IngestToken, error) {
	rows, queryError := store.queries.ListIngestTokens(ctx, sqlcstore.ListIngestTokensParams{
		ProjectID: projectID, Before: pgvalue.TimeOrNil(filter.Before), CursorID: pgvalue.OrNil(filter.CursorID), RowLimit: pgvalue.PageLimit(filter.Limit),
	})
	if queryError != nil {
		return nil, fmt.Errorf("list ingest tokens: %w", queryError)
	}
	return xslices.Map(rows, ingestTokenFrom), nil
}

// GetIngestToken finds a token by ID; the receiver uses it to refuse revoked ones.
func (store *IdentityStore) GetIngestToken(ctx context.Context, tokenID string) (auth.IngestToken, error) {
	row, queryError := store.queries.GetIngestToken(ctx, tokenID)
	if errors.Is(queryError, pgx.ErrNoRows) {
		return auth.IngestToken{}, auth.ErrIngestTokenNotFound
	}
	if queryError != nil {
		return auth.IngestToken{}, fmt.Errorf("get ingest token: %w", queryError)
	}
	return ingestTokenFrom(row), nil
}

// RotateIngestToken issues a successor with the same name and lifetime. The old token keeps working
// for overlap, so senders can switch without a gap.
func (store *IdentityStore) RotateIngestToken(ctx context.Context, projectID, tokenID string, actor auth.Actor, overlap time.Duration, sign func(tokenID string, expiresAt time.Time) (string, error)) (auth.IssuedIngestToken, error) {
	if overlap < 0 || overlap > auth.MaxTokenOverlap {
		return auth.IssuedIngestToken{}, fmt.Errorf("%w: overlap must be between 0 and %d hours", auth.ErrInvalidIdentity, int(auth.MaxTokenOverlap.Hours()))
	}
	var issued auth.IssuedIngestToken
	rotateError := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		old, lockError := queries.LockIngestToken(ctx, sqlcstore.LockIngestTokenParams{ProjectID: projectID, ID: tokenID})
		if errors.Is(lockError, pgx.ErrNoRows) {
			return auth.ErrIngestTokenNotFound
		}
		if lockError != nil {
			return lockError
		}
		now := time.Now().UTC()
		if old.ReplacedBy != nil || !ingestTokenFrom(old).Active(now) {
			return auth.ErrIngestTokenInactive
		}
		nextID, overlapEnds := newID(), now.Add(overlap)
		if replaceError := queries.ReplaceIngestToken(ctx, sqlcstore.ReplaceIngestTokenParams{ProjectID: projectID, ID: tokenID, ReplacedBy: nextID, ExpiresAt: overlapEnds}); replaceError != nil {
			return replaceError
		}
		row, insertError := queries.InsertIngestToken(ctx, sqlcstore.InsertIngestTokenParams{
			ID: nextID, ProjectID: projectID, Name: old.Name, CreatedBy: pgvalue.OrNil(actor.UserID), ExpiresAt: now.Add(old.ExpiresAt.Sub(old.CreatedAt)),
		})
		if insertError != nil {
			return insertError
		}
		issued.Token = ingestTokenFrom(row)
		var signError error
		if issued.JWT, signError = sign(row.ID, row.ExpiresAt); signError != nil {
			return signError
		}
		return recordAudit(ctx, queries, projectID, actor, "ingest_token.rotated", "ingest_token", tokenID, map[string]any{
			"name": row.Name, "replaced_by": nextID, "overlap_hours": overlap.Hours(),
		})
	})
	if rotateError != nil {
		return auth.IssuedIngestToken{}, fmt.Errorf("rotate ingest token: %w", rotateError)
	}
	return issued, nil
}

// RecordIngestTokenUse notes that a sender used the token, at most once in five minutes.
func (store *IdentityStore) RecordIngestTokenUse(ctx context.Context, tokenID string) error {
	if updateError := store.queries.RecordIngestTokenUse(ctx, tokenID); updateError != nil {
		return fmt.Errorf("record ingest token use: %w", updateError)
	}
	return nil
}

// RevokeIngestToken stops a token from working. It reports ErrIngestTokenNotFound when the token is not
// in the project or was already revoked.
func (store *IdentityStore) RevokeIngestToken(ctx context.Context, projectID, tokenID string, actor auth.Actor) error {
	revokeError := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		if _, updateError := queries.RevokeIngestToken(ctx, sqlcstore.RevokeIngestTokenParams{ProjectID: projectID, ID: tokenID}); updateError != nil {
			if errors.Is(updateError, pgx.ErrNoRows) {
				return auth.ErrIngestTokenNotFound
			}
			return updateError
		}
		return recordAudit(ctx, queries, projectID, actor, "ingest_token.revoked", "ingest_token", tokenID, nil)
	})
	if revokeError != nil {
		return fmt.Errorf("revoke ingest token: %w", revokeError)
	}
	return nil
}
