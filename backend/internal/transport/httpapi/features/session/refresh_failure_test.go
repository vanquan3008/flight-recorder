package session

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

type refreshBackend struct {
	*backend
	failMembership bool
	rotations      int
	lifetime       time.Duration
}

func (b *refreshBackend) ListMemberships(context.Context, string) ([]auth.Membership, error) {
	if b.failMembership {
		return nil, errors.New("membership unavailable")
	}
	return []auth.Membership{}, nil
}

func (b *refreshBackend) RefreshSession(_ context.Context, token string, lifetime time.Duration, prepare func(auth.User) error) (string, auth.User, auth.Session, error) {
	if token != "old-token" || b.rotations > 0 {
		return "", auth.User{}, auth.Session{}, auth.ErrSessionNotFound
	}
	if err := prepare(b.user); err != nil {
		return "", auth.User{}, auth.Session{}, err
	}
	b.rotations++
	b.lifetime = lifetime
	return "next-token", b.user, auth.Session{ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func TestRefreshPreparationFailureDoesNotConsumeToken(t *testing.T) {
	b := &refreshBackend{backend: &backend{user: auth.User{ID: "user"}}, failMembership: true}
	handler := New(Config{TokenSecret: []byte("0123456789abcdef0123456789abcdef"), RefreshTokenTTL: time.Hour}, b, nil, nil)
	request := func() *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/refresh", nil)
		r.Header.Set(refreshHeader, "1")
		r.AddCookie(&http.Cookie{Name: refreshCookieName, Value: "old-token"})
		return r
	}
	failed := httptest.NewRecorder()
	handler.refresh(failed, request(), auth.Principal{})
	if failed.Code != 500 || b.rotations != 0 || len(failed.Result().Cookies()) != 0 {
		t.Fatalf("preparation consumed token: %d, rotations=%d", failed.Code, b.rotations)
	}
	b.failMembership = false
	ok := httptest.NewRecorder()
	handler.refresh(ok, request(), auth.Principal{})
	if ok.Code != 200 || b.rotations != 1 || b.lifetime != time.Hour {
		t.Fatalf("retry failed: %d %s", ok.Code, ok.Body)
	}
	cookies := ok.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value != "next-token" || cookies[0].MaxAge > 60 || cookies[0].MaxAge < 58 {
		t.Fatalf("cookie did not honor database expiry: %v", cookies)
	}
	used := httptest.NewRecorder()
	handler.refresh(used, request(), auth.Principal{})
	if used.Code != http.StatusUnauthorized {
		t.Fatal("used token was accepted")
	}
}
