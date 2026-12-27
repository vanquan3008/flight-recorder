package access

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
)

func TestReplicasRecheckMembershipOnEveryRequest(t *testing.T) {
	s := newStore()
	cfg := testConfig()
	cfg.IdentityCacheTTL, cfg.IdentityCacheLimit = 30*time.Second, 10
	a, b := New(cfg, s, nil, nil), New(cfg, s, nil, nil)
	call := func(g *Guard, scope string) int {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		signIn(r, accessToken(t, s.users["owner"]))
		w := httptest.NewRecorder()
		g.Admit(api.Route{Scope: scope, Handler: func(w http.ResponseWriter, _ *http.Request, _ auth.Principal) { w.WriteHeader(204) }})(w, r)
		return w.Code
	}
	if call(a, auth.ScopeRead) != 204 || call(b, auth.ScopeRead) != 204 {
		t.Fatal("could not warm both replicas")
	}
	delete(s.roles, "owner")
	for _, replica := range []*Guard{a, b} {
		for _, scope := range []string{auth.ScopeRead, auth.ScopeWrite} {
			if got := call(replica, scope); got != http.StatusForbidden {
				t.Fatalf("revoked %s returned %d", scope, got)
			}
		}
	}
	s.roles["owner"] = auth.RoleOwner
	if got := call(b, auth.ScopeRead); got != http.StatusNoContent {
		t.Fatalf("restored membership returned %d", got)
	}
}
