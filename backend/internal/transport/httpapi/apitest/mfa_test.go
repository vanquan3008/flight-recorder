package apitest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/config"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render/rendertest"
)

func (backend *identityBackend) GetMFA(context.Context, string) (auth.MFA, error) {
	return backend.mfa, nil
}

func (backend *identityBackend) UseMFAStep(_ context.Context, _ string, step int64) (bool, error) {
	if step <= backend.mfa.LastStep {
		return false, nil
	}
	backend.mfa.LastStep = step
	backend.mfaSteps++
	return true, nil
}

func (backend *identityBackend) UseRecoveryCode(context.Context, string, []byte) (bool, error) {
	return false, nil
}

func (backend *identityBackend) RecordMFAFailure(_ context.Context, _ string, limit int, lock time.Duration) (time.Time, error) {
	if backend.mfaWrong++; backend.mfaWrong >= limit {
		backend.mfaWrong, backend.mfa.LockedUntil = 0, time.Now().Add(lock)
	}
	return backend.mfa.LockedUntil, nil
}

func (backend *identityBackend) DisableMFA(context.Context, string, string, auth.Actor) error {
	backend.mfa = auth.MFA{}
	return nil
}

func TestSignInAsksForTheSecondStepOnlyAfterTheRightPassword(t *testing.T) {
	hash, err := auth.HashPassword("a-long-enough-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := auth.NewTOTPSecret()
	sealed, _ := auth.SealSecret([]byte(testJWTSecret), secret)
	backend := newIdentityBackend(auth.RoleUser)
	backend.user.MFAEnabled, backend.mfa = true, auth.MFA{SealedSecret: sealed, Enabled: true}
	backend.credentials = auth.Credentials{User: backend.user, PasswordHash: hash}
	handler := identityServer(backend)
	login := func(password, code string) *httptest.ResponseRecorder {
		return post(handler, "/api/v1/auth/login", `{"email":"alice@example.com","password":"`+password+`","code":"`+code+`"}`, nil)
	}
	current, _ := auth.TOTPCode(secret, time.Now())

	if response := login("not-the-password-at-all", current); rendertest.ErrorCode(t, response) != "INVALID_CREDENTIALS" || backend.mfaSteps != 0 {
		t.Fatalf("a wrong password with the right code: %d %s", response.Code, response.Body)
	}
	if response := login("a-long-enough-passphrase", ""); response.Code != http.StatusUnauthorized || rendertest.ErrorCode(t, response) != "MFA_REQUIRED" || cookieNamed(response, "tp_refresh") != nil {
		t.Fatalf("the password alone: %d %s", response.Code, response.Body)
	}
	denied := len(backend.denied)
	if response := login("a-long-enough-passphrase", "000000"); rendertest.ErrorCode(t, response) != "INVALID_MFA_CODE" || len(backend.denied) != denied+1 || backend.deniedFor[denied] != "second_factor" || backend.sessions != 0 {
		t.Fatalf("a wrong code: %d %s, %d sessions", response.Code, response.Body, backend.sessions)
	}
	response := login("a-long-enough-passphrase", current)
	if response.Code != http.StatusOK || backend.sessions != 1 || !strings.Contains(response.Body.String(), `"mfa_enabled":true`) || strings.Contains(response.Body.String(), secret) {
		t.Fatalf("both steps: %d %s", response.Code, response.Body)
	}
	if response := login("a-long-enough-passphrase", current); rendertest.ErrorCode(t, response) != "INVALID_MFA_CODE" || backend.sessions != 1 {
		t.Fatalf("the same code a second time: %d %s", response.Code, response.Body)
	}
}

func TestPolicyKeepsAnAccountOutUntilItTurnsTwoStepSignInOn(t *testing.T) {
	requests := map[string]string{"/api/v1/auth/me": http.MethodGet, "/api/v1/services": http.MethodGet, "/api/v1/users": http.MethodGet, "/api/v1/auth/mfa/enable": http.MethodPost}
	for _, test := range []struct {
		policy          string
		admin, enrolled bool
		blocked         bool
	}{
		{auth.RequireMFAOff, true, false, false},
		{auth.RequireMFAAdmins, true, false, true},
		{auth.RequireMFAAdmins, true, true, false},
		{auth.RequireMFAAdmins, false, false, false},
		{auth.RequireMFAAll, false, false, true},
		{auth.RequireMFAAll, false, true, false},
	} {
		backend := newIdentityBackend(auth.RoleOwner)
		backend.user.PlatformAdmin, backend.user.MFAEnabled = test.admin, test.enrolled
		handler := apiRouter(newTestServerWith(backend, func(configuration *config.Config) { configuration.Auth.RequireMFA = test.policy }))
		for path, method := range requests {
			response := call(handler, method, path, `{"code":"000000"}`, "owner")
			open := path == "/api/v1/auth/me" || path == "/api/v1/auth/mfa/enable"
			refused := response.Code == http.StatusForbidden && strings.Contains(response.Body.String(), "MFA_SETUP_REQUIRED")
			if refused != (test.blocked && !open) {
				t.Errorf("%+v %s: %d %s", test, path, response.Code, response.Body)
			}
		}
		view := call(handler, http.MethodGet, "/api/v1/auth/me", "", "owner").Body.String()
		if strings.Contains(view, `"mfa_setup_required":true`) != test.blocked {
			t.Errorf("%+v: session view %s", test, view)
		}
	}
}

func TestWrongCodesLockSignInAndAnAdministratorCannotResetTheirOwnSecondStep(t *testing.T) {
	hash, err := auth.HashPassword("a-long-enough-passphrase")
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := auth.NewTOTPSecret()
	sealed, _ := auth.SealSecret([]byte(testJWTSecret), secret)
	backend := newIdentityBackend(auth.RoleOwner)
	backend.user.MFAEnabled, backend.user.PlatformAdmin, backend.mfa = true, true, auth.MFA{SealedSecret: sealed, Enabled: true}
	backend.credentials = auth.Credentials{User: backend.user, PasswordHash: hash}
	handler := identityServer(backend)
	login := func(code string) *httptest.ResponseRecorder {
		return post(handler, "/api/v1/auth/login", `{"email":"alice@example.com","password":"a-long-enough-passphrase","code":"`+code+`"}`, nil)
	}
	for attempt := 1; attempt < auth.MFAFailureLimit; attempt++ {
		if response := login("000000"); rendertest.ErrorCode(t, response) != "INVALID_MFA_CODE" {
			t.Fatalf("wrong code %d: %d %s", attempt, response.Code, response.Body)
		}
	}
	current, _ := auth.TOTPCode(secret, time.Now())
	for _, code := range []string{"000000", current} {
		response := login(code)
		if response.Code != http.StatusTooManyRequests || rendertest.ErrorCode(t, response) != "MFA_LOCKED" || response.Header().Get("Retry-After") == "" || backend.sessions != 0 {
			t.Fatalf("code %s once locked: %d %s", code, response.Code, response.Body)
		}
	}

	// The second step of the signed-in administrator comes off only with the password and a code.
	own := "01900000-0000-7000-8000-0000000000aa"
	backend.user.ID = own
	if response := call(handler, http.MethodDelete, "/api/v1/users/"+own+"/mfa", "", own); response.Code != http.StatusConflict || !backend.mfa.Enabled {
		t.Fatalf("resetting their own: %d %s", response.Code, response.Body)
	}
	if response := call(handler, http.MethodDelete, "/api/v1/users/01900000-0000-7000-8000-0000000000bb/mfa", "", own); response.Code != http.StatusNoContent || backend.mfa.Enabled {
		t.Fatalf("resetting somebody else's: %d %s", response.Code, response.Body)
	}
}

func (backend *identityBackend) ListMembers(context.Context, string) ([]auth.Member, error) {
	return []auth.Member{{User: backend.user, Role: backend.role}}, nil
}

func TestProjectOwnersDoNotLearnWhoUsesTwoStepSignIn(t *testing.T) {
	backend := newIdentityBackend(auth.RoleOwner)
	backend.user.MFAEnabled = true
	handler := identityServer(backend)
	listed := call(handler, http.MethodGet, "/api/v1/projects/"+testProjectIDForRoutes+"/members", "", "owner")
	if listed.Code != http.StatusOK || !strings.Contains(listed.Body.String(), backend.user.Email) || strings.Contains(listed.Body.String(), "mfa_enabled") {
		t.Fatalf("member list: %d %s", listed.Code, listed.Body)
	}
	if own := call(handler, http.MethodGet, "/api/v1/auth/me", "", "owner"); !strings.Contains(own.Body.String(), `"mfa_enabled":true`) {
		t.Fatalf("their own session: %s", own.Body)
	}
}
