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

// GetMFA returns an account's second factor; the secret stays as stored.
func (store *IdentityStore) GetMFA(ctx context.Context, userID string) (auth.MFA, error) {
	row, queryError := store.queries.GetUser(ctx, userID)
	if errors.Is(queryError, pgx.ErrNoRows) {
		return auth.MFA{}, auth.ErrUserNotFound
	}
	if queryError != nil {
		return auth.MFA{}, fmt.Errorf("get second factor: %w", queryError)
	}
	state := auth.MFA{Enabled: row.TotpEnabledAt != nil, LastStep: row.TotpLastStep}
	if row.TotpSecret != nil {
		state.SealedSecret = *row.TotpSecret
	}
	if row.TotpStartedAt != nil {
		state.StartedAt = *row.TotpStartedAt
	}
	if row.TotpLockedUntil != nil {
		state.LockedUntil = *row.TotpLockedUntil
	}
	return state, nil
}

// SetPendingMFA stores a secret that the account has yet to confirm with a code.
func (store *IdentityStore) SetPendingMFA(ctx context.Context, userID, sealedSecret string) error {
	changed, updateError := store.queries.SetPendingTOTP(ctx, sqlcstore.SetPendingTOTPParams{ID: userID, Secret: &sealedSecret})
	if updateError != nil {
		return fmt.Errorf("store pending second factor: %w", updateError)
	}
	if changed == 0 {
		return auth.ErrMFAAlreadyEnabled
	}
	return nil
}

// EnableMFA turns sealedSecret on if it is still the pending one, with step as the code that confirmed
// it, and replaces the recovery codes.
func (store *IdentityStore) EnableMFA(ctx context.Context, userID, sealedSecret string, step int64, recoveryHashes [][]byte, actor auth.Actor) error {
	enableError := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		changed, updateError := queries.EnableTOTP(ctx, sqlcstore.EnableTOTPParams{ID: userID, Step: step, Secret: &sealedSecret})
		if updateError != nil {
			return updateError
		}
		if changed == 0 {
			return auth.ErrMFASetupExpired
		}
		if deleteError := queries.DeleteRecoveryCodes(ctx, userID); deleteError != nil {
			return deleteError
		}
		if insertError := queries.InsertRecoveryCodes(ctx, sqlcstore.InsertRecoveryCodesParams{UserID: userID, CodeHashes: recoveryHashes}); insertError != nil {
			return insertError
		}
		return recordAudit(ctx, queries, "", actor, "user.mfa_enabled", "user", userID, nil)
	})
	if enableError != nil {
		return fmt.Errorf("enable second factor: %w", enableError)
	}
	return nil
}

// UseMFAStep spends the code of one 30-second step; it reports false when that step or a later one was spent before.
func (store *IdentityStore) UseMFAStep(ctx context.Context, userID string, step int64) (bool, error) {
	changed, updateError := store.queries.UseTOTPStep(ctx, sqlcstore.UseTOTPStepParams{ID: userID, Step: step})
	if updateError != nil {
		return false, fmt.Errorf("use second-factor code: %w", updateError)
	}
	return changed == 1, nil
}

// UseRecoveryCode spends a recovery code; it reports false for an unknown or spent one.
func (store *IdentityStore) UseRecoveryCode(ctx context.Context, userID string, codeHash []byte) (bool, error) {
	changed, updateError := store.queries.UseRecoveryCode(ctx, sqlcstore.UseRecoveryCodeParams{UserID: userID, CodeHash: codeHash})
	if updateError != nil {
		return false, fmt.Errorf("use recovery code: %w", updateError)
	}
	if changed == 0 {
		return false, nil
	}
	return true, store.queries.ResetTOTPFailures(ctx, userID)
}

// RecordMFAFailure counts a wrong code. Reaching limit in a row locks the second step for lock; the
// returned time is zero while it is not locked.
func (store *IdentityStore) RecordMFAFailure(ctx context.Context, userID string, limit int, lock time.Duration) (time.Time, error) {
	until, updateError := store.queries.RecordTOTPFailure(ctx, sqlcstore.RecordTOTPFailureParams{ID: userID, FailureLimit: int32(limit), LockSeconds: lock.Seconds()})
	if updateError != nil && !errors.Is(updateError, pgx.ErrNoRows) {
		return time.Time{}, fmt.Errorf("record wrong second-factor code: %w", updateError)
	}
	if until == nil {
		return time.Time{}, nil
	}
	return *until, nil
}

// ResealMFA replaces a secret encrypted under an earlier key with the same secret under the current one.
func (store *IdentityStore) ResealMFA(ctx context.Context, userID, previous, sealed string) error {
	return store.queries.ReplaceTOTPSecret(ctx, sqlcstore.ReplaceTOTPSecretParams{ID: userID, Previous: &previous, Secret: &sealed})
}

// DisableMFA removes an account's second factor, or a setup it never confirmed, and its recovery codes. action names who did it in the
// audit trail: the account itself (user.mfa_disabled) or an administrator (user.mfa_reset).
func (store *IdentityStore) DisableMFA(ctx context.Context, userID, action string, actor auth.Actor) error {
	disableError := store.inTransaction(ctx, func(queries *sqlcstore.Queries) error {
		changed, updateError := queries.ClearTOTP(ctx, userID)
		if updateError != nil {
			return updateError
		}
		if changed == 0 {
			return auth.ErrMFANotEnabled
		}
		if deleteError := queries.DeleteRecoveryCodes(ctx, userID); deleteError != nil {
			return deleteError
		}
		return recordAudit(ctx, queries, "", actor, action, "user", userID, nil)
	})
	if disableError != nil {
		return fmt.Errorf("disable second factor: %w", disableError)
	}
	return nil
}
