package access

import (
	"context"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

func TestStreamAuthorizationRechecksMembershipAndAccount(t *testing.T) {
	s := newStore()
	guard := newGuard(s)
	user := s.users["owner"]
	principal := auth.Principal{ProjectID: testProjectID, UserID: user.ID}
	claims := auth.Claims{Subject: user.ID, TokenVersion: user.TokenVersion(), ExpiresAt: time.Now().Add(time.Hour)}
	allowed := func() bool { return guard.streamAllowed(context.Background(), principal, claims) }
	if !allowed() {
		t.Fatal("active member lost access")
	}
	delete(s.roles, user.ID)
	if allowed() {
		t.Fatal("revoked member retained stream")
	}
	s.roles[user.ID] = auth.RoleOwner
	now := time.Now()
	user.DisabledAt = &now
	s.users[user.ID] = user
	if allowed() {
		t.Fatal("disabled user retained stream")
	}
	delete(s.users, user.ID)
	if allowed() {
		t.Fatal("missing account retained stream")
	}
}
