package session

import (
	"context"
	"fmt"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

// MFAStore keeps second factors. Secrets pass through it encrypted.
type MFAStore interface {
	GetMFA(ctx context.Context, userID string) (auth.MFA, error)
	SetPendingMFA(ctx context.Context, userID, sealedSecret string) error
	// EnableMFA turns on sealedSecret, the pending secret whose code was checked.
	EnableMFA(ctx context.Context, userID, sealedSecret string, step int64, recoveryHashes [][]byte, actor auth.Actor) error
	UseMFAStep(ctx context.Context, userID string, step int64) (bool, error)
	UseRecoveryCode(ctx context.Context, userID string, codeHash []byte) (bool, error)
	// RecordMFAFailure counts a wrong code and returns until when the second step is locked, if it is.
	RecordMFAFailure(ctx context.Context, userID string, limit int, lock time.Duration) (time.Time, error)
	ResealMFA(ctx context.Context, userID, previous, sealed string) error
	DisableMFA(ctx context.Context, userID, action string, actor auth.Actor) error
}

// MFA checks and manages second factors. Keys encrypt the stored secrets: the first is current, the
// rest still open what an earlier one sealed.
type MFA struct {
	Store  MFAStore
	Keys   [][]byte
	Issuer string
	Now    func() time.Time
}

func (mfa MFA) now() time.Time {
	if mfa.Now != nil {
		return mfa.Now()
	}
	return time.Now()
}

// Check passes an account without a second factor. Otherwise code must be the current code of its
// authenticator app or an unused recovery code: auth.ErrMFARequired without one, auth.ErrInvalidMFACode
// for a wrong one, and an auth.MFALockedError once too many wrong ones came in a row.
func (mfa MFA) Check(ctx context.Context, user auth.User, code string) error {
	if !user.MFAEnabled {
		return nil
	}
	code = auth.CleanCode(code)
	if code == "" {
		return auth.ErrMFARequired
	}
	state, err := mfa.Store.GetMFA(ctx, user.ID)
	if err != nil {
		return fmt.Errorf("load second factor: %w", err)
	}
	if state.LockedUntil.After(mfa.now()) {
		return &auth.MFALockedError{Until: state.LockedUntil}
	}
	if !auth.IsTOTPCode(code) {
		spent, err := mfa.Store.UseRecoveryCode(ctx, user.ID, auth.HashRecoveryCode(code))
		return mfa.spent(ctx, user.ID, spent, err)
	}
	secret, current, err := auth.OpenSecret(mfa.Keys, state.SealedSecret)
	if err != nil {
		return err
	}
	step, ok := auth.VerifyTOTP(secret, code, mfa.now(), state.LastStep)
	if !ok {
		return mfa.failed(ctx, user.ID)
	}
	spent, err := mfa.Store.UseMFAStep(ctx, user.ID, step)
	if err := mfa.spent(ctx, user.ID, spent, err); err != nil {
		return err
	}
	if !current {
		// Best effort: the secret keeps working under the earlier key until that key is removed.
		if sealed, sealError := auth.SealSecret(mfa.Keys[0], secret); sealError == nil {
			_ = mfa.Store.ResealMFA(ctx, user.ID, state.SealedSecret, sealed)
		}
	}
	return nil
}

func (mfa MFA) spent(ctx context.Context, userID string, spent bool, err error) error {
	if err != nil {
		return err
	}
	if !spent {
		return mfa.failed(ctx, userID)
	}
	return nil
}

// failed counts a wrong code. The one that reaches the limit says that the second step is now locked.
func (mfa MFA) failed(ctx context.Context, userID string) error {
	until, err := mfa.Store.RecordMFAFailure(ctx, userID, auth.MFAFailureLimit, auth.MFALockout)
	if err != nil {
		return fmt.Errorf("count wrong code: %w", err)
	}
	if until.After(mfa.now()) {
		return &auth.MFALockedError{Until: until}
	}
	return auth.ErrInvalidMFACode
}

// Begin creates a secret for the account to add to an authenticator app. It works only once Confirm sees a code from it.
func (mfa MFA) Begin(ctx context.Context, user auth.User) (secret, link string, err error) {
	if user.MFAEnabled {
		return "", "", auth.ErrMFAAlreadyEnabled
	}
	if secret, err = auth.NewTOTPSecret(); err != nil {
		return "", "", err
	}
	sealed, err := auth.SealSecret(mfa.Keys[0], secret)
	if err != nil {
		return "", "", err
	}
	if err := mfa.Store.SetPendingMFA(ctx, user.ID, sealed); err != nil {
		return "", "", err
	}
	return secret, auth.TOTPAuthURL(mfa.Issuer, user.Email, secret), nil
}

// Confirm turns the second factor on and returns the recovery codes, which are shown once.
func (mfa MFA) Confirm(ctx context.Context, user auth.User, code string, actor auth.Actor) ([]string, error) {
	state, err := mfa.Store.GetMFA(ctx, user.ID)
	if err != nil {
		return nil, fmt.Errorf("load second factor: %w", err)
	}
	if state.Enabled {
		return nil, auth.ErrMFAAlreadyEnabled
	}
	if state.SealedSecret == "" {
		return nil, auth.ErrMFANotEnabled
	}
	if mfa.now().Sub(state.StartedAt) > auth.MFASetupTTL {
		return nil, auth.ErrMFASetupExpired
	}
	secret, _, err := auth.OpenSecret(mfa.Keys, state.SealedSecret)
	if err != nil {
		return nil, err
	}
	step, ok := auth.VerifyTOTP(secret, auth.CleanCode(code), mfa.now(), 0)
	if !ok {
		return nil, auth.ErrInvalidMFACode
	}
	codes, hashes, err := auth.NewRecoveryCodes()
	if err != nil {
		return nil, err
	}
	return codes, mfa.Store.EnableMFA(ctx, user.ID, state.SealedSecret, step, hashes, actor)
}

// Disable turns the second factor off for an account that proved itself with a current code.
func (mfa MFA) Disable(ctx context.Context, user auth.User, code string, actor auth.Actor) error {
	if !user.MFAEnabled {
		return auth.ErrMFANotEnabled
	}
	if auth.CleanCode(code) == "" {
		return auth.ErrInvalidMFACode
	}
	if err := mfa.Check(ctx, user, code); err != nil {
		return err
	}
	return mfa.Store.DisableMFA(ctx, user.ID, "user.mfa_disabled", actor)
}
