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

func sign(tokenID string, _ time.Time) (string, error) { return "jwt-" + tokenID, nil }

func TestRotatedTokenOverlapsItsSuccessorIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	actor := auth.Actor{UserID: pgtest.User(t, database).ID}
	ctx, now := t.Context(), time.Now()
	first, err := database.CreateIngestToken(ctx, scope.ProjectID, actor, auth.CreateIngestTokenParams{Name: "checkout", ExpiresAt: now.Add(90 * 24 * time.Hour)}, sign)
	if err != nil {
		t.Fatal(err)
	}
	next, err := database.RotateIngestToken(ctx, scope.ProjectID, first.Token.ID, actor, 2*time.Hour, sign)
	if err != nil {
		t.Fatal(err)
	}
	if next.JWT != "jwt-"+next.Token.ID || next.Token.Name != "checkout" || next.Token.ExpiresAt.Sub(now.Add(90*24*time.Hour)).Abs() > time.Minute {
		t.Fatalf("successor = %+v", next)
	}
	old, err := database.GetIngestToken(ctx, first.Token.ID)
	if err != nil || old.ReplacedBy != next.Token.ID || !old.Active(now.Add(time.Hour)) || old.Active(now.Add(3*time.Hour)) {
		t.Fatalf("replaced token = %+v, %v; want it to work for two hours more", old, err)
	}

	// Neither a replaced nor a revoked token can be rotated, and a name stays taken by the successor.
	if _, err := database.RotateIngestToken(ctx, scope.ProjectID, first.Token.ID, actor, 0, sign); !errors.Is(err, auth.ErrIngestTokenInactive) {
		t.Fatalf("second rotation of one token: %v", err)
	}
	if _, err := database.CreateIngestToken(ctx, scope.ProjectID, actor, auth.CreateIngestTokenParams{Name: "checkout"}, sign); !errors.Is(err, auth.ErrIngestTokenExists) {
		t.Fatalf("reusing the name: %v", err)
	}
	if err := database.RevokeIngestToken(ctx, scope.ProjectID, next.Token.ID, actor); err != nil {
		t.Fatal(err)
	}
	if _, err := database.RotateIngestToken(ctx, scope.ProjectID, next.Token.ID, actor, 0, sign); !errors.Is(err, auth.ErrIngestTokenInactive) {
		t.Fatalf("rotating a revoked token: %v", err)
	}
	for _, overlap := range []time.Duration{-time.Hour, auth.MaxTokenOverlap + time.Hour} {
		if _, err := database.RotateIngestToken(ctx, scope.ProjectID, next.Token.ID, actor, overlap, sign); !errors.Is(err, auth.ErrInvalidIdentity) {
			t.Fatalf("overlap %s: %v", overlap, err)
		}
	}
	if _, err := database.RotateIngestToken(ctx, "01900000-0000-7000-8000-0000000000ff", next.Token.ID, actor, 0, sign); !errors.Is(err, auth.ErrIngestTokenNotFound) {
		t.Fatalf("rotating from another project: %v", err)
	}
}

func TestRotationNeverExtendsATokenAndHappensOnceIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	actor := auth.Actor{UserID: pgtest.User(t, database).ID}
	expires := time.Now().Add(time.Hour)
	token, err := database.CreateIngestToken(t.Context(), scope.ProjectID, actor, auth.CreateIngestTokenParams{Name: "short", ExpiresAt: expires}, sign)
	if err != nil {
		t.Fatal(err)
	}
	var succeeded atomic.Int32
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			if _, err := database.RotateIngestToken(t.Context(), scope.ProjectID, token.Token.ID, actor, 24*time.Hour, sign); err == nil {
				succeeded.Add(1)
			} else if !errors.Is(err, auth.ErrIngestTokenInactive) {
				t.Error(err)
			}
		})
	}
	group.Wait()
	old, err := database.GetIngestToken(t.Context(), token.Token.ID)
	if err != nil || succeeded.Load() != 1 || old.ExpiresAt.After(expires.Add(time.Second)) {
		t.Fatalf("%d rotations succeeded, old token expires %s, want one and no later than %s (%v)", succeeded.Load(), old.ExpiresAt, expires, err)
	}
}

func TestTokenUseIsSampledIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	token, err := database.CreateIngestToken(t.Context(), scope.ProjectID, auth.Actor{}, auth.CreateIngestTokenParams{Name: "busy"}, sign)
	if err != nil {
		t.Fatal(err)
	}
	if token.Token.LastUsedAt != nil {
		t.Fatalf("a new token was used at %s", token.Token.LastUsedAt)
	}
	use := func() time.Time {
		if err := database.RecordIngestTokenUse(t.Context(), token.Token.ID); err != nil {
			t.Fatal(err)
		}
		used, err := database.GetIngestToken(t.Context(), token.Token.ID)
		if err != nil || used.LastUsedAt == nil {
			t.Fatalf("%+v, %v", used, err)
		}
		return *used.LastUsedAt
	}
	first := use()
	if second := use(); !second.Equal(first) {
		t.Fatalf("a second use within five minutes wrote again: %s then %s", first, second)
	}
	if _, err := database.Pool.Exec(t.Context(), "UPDATE ingest_tokens SET last_used_at = last_used_at - interval '6 minutes' WHERE id = $1", token.Token.ID); err != nil {
		t.Fatal(err)
	}
	if third := use(); third.Before(first) {
		t.Fatalf("a use after five minutes was not recorded: %s", third)
	}
}

func TestSignInsAndFiltersInTheAuditTrailIntegration(t *testing.T) {
	database, scope := pgtest.NewScope(t)
	user := pgtest.User(t, database)
	ctx := auth.WithOrigin(t.Context(), auth.Origin{RequestID: "req-signin", ClientIP: "203.0.113.9"})
	if _, _, err := database.CreateSession(ctx, user.ID, "browser", time.Hour); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{user.ID, ""} {
		if err := database.RecordSignInDenied(ctx, id, "password"); err != nil {
			t.Fatal(err)
		}
	}
	list := func(filter auth.AuditFilter) (actions []string) {
		filter.Limit = 100
		events, err := database.ListPlatformAuditEvents(t.Context(), filter)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.RequestID == "req-signin" {
				actions = append(actions, event.Action+":"+event.TargetID)
			}
		}
		return actions
	}
	if got := list(auth.AuditFilter{Action: "session."}); len(got) != 3 || got[0] != "session.denied:unknown" || got[2] != "session.started:"+user.ID {
		t.Fatalf("sign-in entries = %v", got)
	}
	if got := list(auth.AuditFilter{ActorUserID: user.ID}); len(got) != 1 || got[0] != "session.started:"+user.ID {
		t.Fatalf("entries by the user = %v", got)
	}
	if got := list(auth.AuditFilter{Action: "session.", To: time.Now().Add(-time.Hour)}); len(got) != 0 {
		t.Fatalf("entries before the window = %v", got)
	}

	if err := database.RecordExport(t.Context(), scope.ProjectID, auth.Actor{UserID: user.ID}, "logs", map[string]any{"limit": 5}); err != nil {
		t.Fatal(err)
	}
	events, err := database.ListAuditEvents(t.Context(), scope.ProjectID, auth.AuditFilter{Action: "logs.exported", Limit: 10})
	if err != nil || len(events) != 1 || events[0].ActorUserID != user.ID {
		t.Fatalf("export entries = %+v, %v", events, err)
	}
}
