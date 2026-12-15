package identity_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/storage/postgres/integration/pgtest"
)

func TestSessionPolicyAndPreparedRotationIntegration(t *testing.T) {
	db := pgtest.OpenDatabase(t)
	t.Cleanup(db.Close)
	ctx := context.Background()
	user := pgtest.User(t, db)
	for _, lifetime := range []time.Duration{time.Hour, 60 * 24 * time.Hour} {
		token, session, err := db.CreateSession(ctx, user.ID, "policy-test", lifetime)
		if err != nil {
			t.Fatal(err)
		}
		var created, expiry, maximum time.Time
		err = db.Pool.QueryRow(ctx, "SELECT created_at, expires_at, max_expires_at FROM sessions WHERE user_id=$1 ORDER BY created_at DESC LIMIT 1", user.ID).Scan(&created, &expiry, &maximum)
		if err != nil {
			t.Fatal(err)
		}
		if maximum.Sub(created) != lifetime || expiry.Sub(created) != min(lifetime, 7*24*time.Hour) || !session.ExpiresAt.Equal(expiry) {
			t.Fatalf("session policy mismatch: lifetime=%s idle=%s absolute=%s", lifetime, expiry.Sub(created), maximum.Sub(created))
		}
		unavailable := errors.New("response construction unavailable")
		if _, _, _, err := db.RefreshSession(ctx, token, lifetime, func(auth.User) error { return unavailable }); !errors.Is(err, unavailable) {
			t.Fatalf("preparation failure lost: %v", err)
		}
		// Move this disposable session near its absolute bound without waiting an hour.
		_, err = db.Pool.Exec(ctx, "UPDATE sessions SET max_expires_at=now()+interval '1 minute', expires_at=LEAST(expires_at,now()+interval '1 minute') WHERE user_id=$1", user.ID)
		if err != nil {
			t.Fatal(err)
		}
		next, refreshed, renewed, err := db.RefreshSession(ctx, token, lifetime, func(found auth.User) error {
			if found.ID != user.ID {
				return errors.New("wrong user")
			}
			return nil
		})
		if err != nil || next == "" || refreshed.ID != user.ID || time.Until(renewed.ExpiresAt) > time.Minute {
			t.Fatalf("rotation did not preserve absolute bound: user=%s expiry=%s err=%v", refreshed.ID, renewed.ExpiresAt, err)
		}
		if _, _, _, err := db.RefreshSession(ctx, token, lifetime, nil); !errors.Is(err, auth.ErrSessionNotFound) {
			t.Fatalf("old token reused: %v", err)
		}
	}
}
