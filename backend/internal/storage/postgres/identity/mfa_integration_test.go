package identity_test

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestSecondFactorIsStoredAndSpentOnceIntegration(t *testing.T) {
	database, _ := pgtest.NewScope(t)
	user := pgtest.User(t, database)
	ctx, actor := t.Context(), auth.Actor{UserID: user.ID}
	_, hashes, err := auth.NewRecoveryCodes()
	if err != nil {
		t.Fatal(err)
	}
	if err := database.EnableMFA(ctx, user.ID, "v1:sealed", 10, hashes, actor); !errors.Is(err, auth.ErrMFASetupExpired) {
		t.Fatalf("enabling without a pending secret: %v", err)
	}
	if err := database.SetPendingMFA(ctx, user.ID, "v1:first"); err != nil {
		t.Fatal(err)
	}
	if err := database.SetPendingMFA(ctx, user.ID, "v1:sealed"); err != nil {
		t.Fatalf("restarting a setup: %v", err)
	}
	if loaded, _ := database.GetUser(ctx, user.ID); loaded.MFAEnabled {
		t.Fatal("a pending setup counts as enabled")
	}
	if err := database.EnableMFA(ctx, user.ID, "v1:first", 10, hashes, actor); !errors.Is(err, auth.ErrMFASetupExpired) {
		t.Fatalf("enabling the secret a later setup replaced: %v", err)
	}
	if err := database.EnableMFA(ctx, user.ID, "v1:sealed", 10, hashes, actor); err != nil {
		t.Fatal(err)
	}
	state, err := database.GetMFA(ctx, user.ID)
	loaded, _ := database.GetUser(ctx, user.ID)
	if err != nil || !state.Enabled || state.SealedSecret != "v1:sealed" || state.LastStep != 10 || !loaded.MFAEnabled || time.Since(state.StartedAt) > time.Minute {
		t.Fatalf("state = %+v, %v", state, err)
	}
	if err := database.SetPendingMFA(ctx, user.ID, "v1:other"); !errors.Is(err, auth.ErrMFAAlreadyEnabled) {
		t.Fatalf("replacing an active secret: %v", err)
	}

	// The same code or recovery code, sent several times at once, signs in once.
	var steps, codes atomic.Int32
	var group sync.WaitGroup
	for range 6 {
		group.Go(func() {
			if ok, err := database.UseMFAStep(ctx, user.ID, 11); err != nil {
				t.Error(err)
			} else if ok {
				steps.Add(1)
			}
			if ok, err := database.UseRecoveryCode(ctx, user.ID, hashes[0]); err != nil {
				t.Error(err)
			} else if ok {
				codes.Add(1)
			}
		})
	}
	group.Wait()
	if steps.Load() != 1 || codes.Load() != 1 {
		t.Fatalf("a code worked %d times and a recovery code %d times", steps.Load(), codes.Load())
	}
	if ok, _ := database.UseMFAStep(ctx, user.ID, 10); ok {
		t.Fatal("an older code worked after a newer one")
	}
	// Wrong codes sent at once are each counted; the one that reaches the limit locks, and a right code unlocks the count.
	var wrong sync.WaitGroup
	for range 4 {
		wrong.Go(func() {
			if until, err := database.RecordMFAFailure(ctx, user.ID, 5, time.Hour); err != nil || !until.IsZero() {
				t.Errorf("a wrong code below the limit: %v, %v", until, err)
			}
		})
	}
	wrong.Wait()
	until, err := database.RecordMFAFailure(ctx, user.ID, 5, time.Hour)
	if state, _ := database.GetMFA(ctx, user.ID); err != nil || time.Until(until) < 59*time.Minute || !state.LockedUntil.Equal(until) {
		t.Fatalf("the fifth wrong code: locked until %v, %v", until, err)
	}
	if ok, err := database.UseMFAStep(ctx, user.ID, 12); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if state, _ := database.GetMFA(ctx, user.ID); !state.LockedUntil.IsZero() {
		t.Fatalf("a right code left the lock in place: %v", state.LockedUntil)
	}
	if until, err := database.RecordMFAFailure(ctx, user.ID, 5, time.Hour); err != nil || !until.IsZero() {
		t.Fatalf("the count did not start again: %v, %v", until, err)
	}
	if ok, err := database.UseRecoveryCode(ctx, user.ID, hashes[1]); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := database.ResealMFA(ctx, user.ID, "v1:sealed", "v1:resealed"); err != nil {
		t.Fatal(err)
	}

	if err := database.DisableMFA(ctx, user.ID, "user.mfa_reset", actor); err != nil {
		t.Fatal(err)
	}
	if err := database.DisableMFA(ctx, user.ID, "user.mfa_reset", actor); !errors.Is(err, auth.ErrMFANotEnabled) {
		t.Fatalf("resetting twice: %v", err)
	}
	if state, _ := database.GetMFA(ctx, user.ID); state.Enabled || state.SealedSecret != "" {
		t.Fatalf("after the reset: %+v", state)
	}
	if left := pgtest.CountRows(t, database, "SELECT count(*) FROM mfa_recovery_codes WHERE user_id = $1", user.ID); left != 0 {
		t.Fatalf("%d recovery codes outlived the reset", left)
	}
	events, err := database.ListPlatformAuditEvents(ctx, auth.AuditFilter{Action: "user.mfa_", ActorUserID: user.ID, Limit: 10})
	if err != nil || len(events) != 2 || events[0].Action != "user.mfa_reset" || events[1].Action != "user.mfa_enabled" || len(events[0].Detail) != 0 {
		t.Fatalf("audit = %+v, %v", events, err)
	}
}

// A setup that was started and never confirmed can be cleared, so its key does not wait for ever.
func TestAPendingSetupCanBeResetIntegration(t *testing.T) {
	database, _ := pgtest.NewScope(t)
	user := pgtest.User(t, database)
	if err := database.SetPendingMFA(t.Context(), user.ID, "v1:pending"); err != nil {
		t.Fatal(err)
	}
	if until, err := database.RecordMFAFailure(t.Context(), user.ID, 1, time.Hour); err != nil || !until.IsZero() {
		t.Fatalf("a wrong code against a setup that is not on: %v, %v", until, err)
	}
	if err := database.DisableMFA(t.Context(), user.ID, "user.mfa_reset", auth.Actor{}); err != nil {
		t.Fatal(err)
	}
	if state, _ := database.GetMFA(t.Context(), user.ID); state.SealedSecret != "" || !state.StartedAt.IsZero() {
		t.Fatalf("after the reset: %+v", state)
	}
}
