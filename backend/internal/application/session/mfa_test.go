package session

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

// memoryMFA keeps one account's second factor the way the database does.
type memoryMFA struct {
	state    auth.MFA
	recovery [][]byte
	audit    []string
	failures int
	now      func() time.Time
}

func (store *memoryMFA) GetMFA(context.Context, string) (auth.MFA, error) { return store.state, nil }
func (store *memoryMFA) SetPendingMFA(_ context.Context, _, sealed string) error {
	if store.state.Enabled {
		return auth.ErrMFAAlreadyEnabled
	}
	store.state = auth.MFA{SealedSecret: sealed, StartedAt: store.now()}
	return nil
}
func (store *memoryMFA) EnableMFA(_ context.Context, _, sealed string, step int64, hashes [][]byte, _ auth.Actor) error {
	if store.state.Enabled || store.state.SealedSecret != sealed {
		return auth.ErrMFASetupExpired
	}
	store.state.Enabled, store.state.LastStep, store.recovery = true, step, hashes
	store.audit = append(store.audit, "user.mfa_enabled")
	return nil
}
func (store *memoryMFA) RecordMFAFailure(_ context.Context, _ string, limit int, lock time.Duration) (time.Time, error) {
	if store.failures++; store.failures >= limit {
		store.failures, store.state.LockedUntil = 0, store.now().Add(lock)
	}
	return store.state.LockedUntil, nil
}
func (store *memoryMFA) UseMFAStep(_ context.Context, _ string, step int64) (bool, error) {
	if step <= store.state.LastStep {
		return false, nil
	}
	store.state.LastStep, store.failures = step, 0
	return true, nil
}
func (store *memoryMFA) UseRecoveryCode(_ context.Context, _ string, hash []byte) (bool, error) {
	for index, known := range store.recovery {
		if bytes.Equal(known, hash) {
			store.recovery, store.failures = append(store.recovery[:index], store.recovery[index+1:]...), 0
			return true, nil
		}
	}
	return false, nil
}
func (store *memoryMFA) ResealMFA(_ context.Context, _, previous, sealed string) error {
	if store.state.SealedSecret == previous {
		store.state.SealedSecret = sealed
	}
	return nil
}
func (store *memoryMFA) DisableMFA(_ context.Context, _, action string, _ auth.Actor) error {
	store.state, store.recovery = auth.MFA{}, nil
	store.audit = append(store.audit, action)
	return nil
}

func TestTwoStepSignInFromSetupToRemoval(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ctx, store := context.Background(), &memoryMFA{now: func() time.Time { return now }}
	oldKey, newKey := []byte("old-signing-secret-0123456789abcdef"), []byte("new-signing-secret-0123456789abcdef")
	mfa := MFA{Store: store, Keys: [][]byte{oldKey}, Issuer: "TracePilot", Now: func() time.Time { return now }}
	user := auth.User{ID: "user", Email: "ann@example.com"}
	code := func(secret string) string { text, _ := auth.TOTPCode(secret, now); return text }

	if err := mfa.Check(ctx, user, ""); err != nil {
		t.Fatalf("an account without a second factor: %v", err)
	}
	if _, err := mfa.Confirm(ctx, user, "123456", auth.Actor{}); !errors.Is(err, auth.ErrMFANotEnabled) {
		t.Fatalf("confirming before a setup: %v", err)
	}
	secret, link, err := mfa.Begin(ctx, user)
	if err != nil || link == "" || store.state.SealedSecret == secret || store.state.Enabled {
		t.Fatalf("begin: %v, stored %q", err, store.state.SealedSecret)
	}
	if _, err := mfa.Confirm(ctx, user, "000000", auth.Actor{}); !errors.Is(err, auth.ErrInvalidMFACode) || store.state.Enabled {
		t.Fatalf("a wrong first code: %v", err)
	}
	recovery, err := mfa.Confirm(ctx, user, code(secret), auth.Actor{})
	if err != nil || len(recovery) != 8 || !store.state.Enabled {
		t.Fatalf("confirm: %v", err)
	}
	user.MFAEnabled = true

	for attempt, want := range map[string]error{"": auth.ErrMFARequired, "000000": auth.ErrInvalidMFACode, "not-a-code": auth.ErrInvalidMFACode,
		code(secret): auth.ErrInvalidMFACode /* the code that confirmed the setup is spent */} {
		if err := mfa.Check(ctx, user, attempt); !errors.Is(err, want) {
			t.Errorf("code %q: %v, want %v", attempt, err, want)
		}
	}
	now = now.Add(time.Minute)
	typed := code(secret)
	if err := mfa.Check(ctx, user, " "+typed[:3]+" "+typed[3:]+" "); err != nil {
		t.Fatalf("the current code: %v", err)
	}
	if err := mfa.Check(ctx, user, code(secret)); !errors.Is(err, auth.ErrInvalidMFACode) {
		t.Fatalf("the same code again: %v", err)
	}
	if err := mfa.Check(ctx, user, recovery[0]); err != nil {
		t.Fatalf("a recovery code: %v", err)
	}
	if err := mfa.Check(ctx, user, recovery[0]); !errors.Is(err, auth.ErrInvalidMFACode) {
		t.Fatalf("a recovery code twice: %v", err)
	}

	// After the signing secret rotates, the stored secret still opens and moves to the new key.
	mfa.Keys, now = [][]byte{newKey, oldKey}, now.Add(time.Minute)
	sealedBefore := store.state.SealedSecret
	if err := mfa.Check(ctx, user, code(secret)); err != nil || store.state.SealedSecret == sealedBefore {
		t.Fatalf("after a key rotation: %v", err)
	}
	mfa.Keys, now = [][]byte{newKey}, now.Add(time.Minute)
	if err := mfa.Check(ctx, user, code(secret)); err != nil {
		t.Fatalf("once the old key is gone: %v", err)
	}

	if _, _, err := mfa.Begin(ctx, user); !errors.Is(err, auth.ErrMFAAlreadyEnabled) {
		t.Fatalf("a second setup: %v", err)
	}
	if err := mfa.Disable(ctx, user, "", auth.Actor{}); !errors.Is(err, auth.ErrInvalidMFACode) || !store.state.Enabled {
		t.Fatalf("turning it off without a code: %v", err)
	}
	now = now.Add(time.Minute)
	if err := mfa.Disable(ctx, user, code(secret), auth.Actor{}); err != nil || store.state.Enabled || len(store.audit) != 2 {
		t.Fatalf("turning it off: %v, audit %v", err, store.audit)
	}
}

func TestWrongCodesLockTheSecondStepAndASetupKeyExpires(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ctx, store := context.Background(), &memoryMFA{now: func() time.Time { return now }}
	mfa := MFA{Store: store, Keys: [][]byte{[]byte("signing-secret-0123456789abcdef-0123")}, Now: func() time.Time { return now }}
	user := auth.User{ID: "user", Email: "ann@example.com"}
	code := func(secret string) string { text, _ := auth.TOTPCode(secret, now); return text }

	// A key left unconfirmed stops working, and a setup started again replaces it.
	stale, _, err := mfa.Begin(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(auth.MFASetupTTL + time.Second)
	if _, err := mfa.Confirm(ctx, user, code(stale), auth.Actor{}); !errors.Is(err, auth.ErrMFASetupExpired) {
		t.Fatalf("a setup key past its time: %v", err)
	}
	secret, _, _ := mfa.Begin(ctx, user)
	if _, err := mfa.Confirm(ctx, user, code(stale), auth.Actor{}); !errors.Is(err, auth.ErrInvalidMFACode) {
		t.Fatalf("the replaced key: %v", err)
	}
	recovery, err := mfa.Confirm(ctx, user, code(secret), auth.Actor{})
	if err != nil {
		t.Fatal(err)
	}
	user.MFAEnabled = true

	for attempt := 1; attempt < auth.MFAFailureLimit; attempt++ {
		if err := mfa.Check(ctx, user, "000000"); !errors.Is(err, auth.ErrInvalidMFACode) {
			t.Fatalf("wrong code %d: %v", attempt, err)
		}
	}
	var locked *auth.MFALockedError
	if err := mfa.Check(ctx, user, "wrong-recovery-code"); !errors.As(err, &locked) || !locked.Until.Equal(now.Add(auth.MFALockout)) {
		t.Fatalf("the wrong code that reaches the limit: %v", err)
	}
	now = now.Add(time.Minute)
	for _, right := range []string{code(secret), recovery[0]} {
		if err := mfa.Check(ctx, user, right); !errors.Is(err, auth.ErrMFALocked) {
			t.Fatalf("a right code while locked: %v", err)
		}
	}
	if len(store.recovery) != 8 {
		t.Fatal("a locked attempt spent a recovery code")
	}
	now = now.Add(auth.MFALockout)
	if err := mfa.Check(ctx, user, code(secret)); err != nil {
		t.Fatalf("after the lock: %v", err)
	}
	if err := mfa.Check(ctx, user, "000000"); !errors.Is(err, auth.ErrInvalidMFACode) || store.failures != 1 {
		t.Fatalf("a success must start the count again: %v, %d failures", err, store.failures)
	}

	// Without the key that sealed it, the secret cannot be checked; that is not a wrong code.
	mfa.Keys = [][]byte{[]byte("another-signing-secret-0123456789abcd")}
	if err := mfa.Check(ctx, user, "123456"); !errors.Is(err, auth.ErrMFASecretUnusable) || store.failures != 1 {
		t.Fatalf("an unreadable secret: %v", err)
	}
	if err := mfa.Check(ctx, user, recovery[1]); err != nil {
		t.Fatalf("a recovery code still works then: %v", err)
	}
}
