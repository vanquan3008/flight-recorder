package access

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/auth"
	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/api"
)

type slowAuthStore struct {
	*store
	calls   atomic.Int32
	entered chan struct{}
	resume  chan struct{}
}

func (s *slowAuthStore) GetUser(ctx context.Context, id string) (auth.User, error) {
	s.calls.Add(1)
	select {
	case s.entered <- struct{}{}:
	default:
	}
	select {
	case <-s.resume:
		return s.store.GetUser(ctx, id)
	case <-ctx.Done():
		return auth.User{}, ctx.Err()
	}
}

func TestAdmissionBoundsDatabaseAuthentication(t *testing.T) {
	s := &slowAuthStore{store: newStore(), entered: make(chan struct{}, 1), resume: make(chan struct{})}
	cfg := testConfig()
	cfg.MaxConcurrentQueries = 1
	g := New(cfg, s, nil, nil)
	handle := g.Admit(api.Route{Scope: auth.ScopeRead, TelemetryQuery: true, Handler: func(w http.ResponseWriter, _ *http.Request, _ auth.Principal) { w.WriteHeader(204) }})
	request := func() *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		signIn(r, accessToken(t, s.users["owner"]))
		return r
	}
	first := httptest.NewRecorder()
	firstRequest := request()
	done := make(chan struct{})
	go func() { defer close(done); handle(first, firstRequest) }()
	defer func() { close(s.resume); <-done }()
	select {
	case <-s.entered:
	case <-time.After(time.Second):
		t.Fatal("authentication did not start")
	}
	second := httptest.NewRecorder()
	handle(second, request())
	if second.Code != 503 || s.calls.Load() != 1 {
		t.Fatalf("overload reached DB: status=%d reads=%d", second.Code, s.calls.Load())
	}
}

func TestTelemetrySaturationDoesNotHoldMetadataSlots(t *testing.T) {
	s := newStore()
	g := newGuard(s)
	for range cap(g.queries.slots) {
		g.queries.slots <- struct{}{}
	}
	r := httptest.NewRequest("GET", "/api/v1/incidents", nil)
	signIn(r, accessToken(t, s.users["owner"]))
	w := httptest.NewRecorder()
	g.Admit(api.Route{Scope: auth.ScopeRead, Handler: func(w http.ResponseWriter, _ *http.Request, _ auth.Principal) { w.WriteHeader(204) }})(w, r)
	if w.Code != 204 {
		t.Fatalf("metadata was blocked by telemetry: %d %s", w.Code, w.Body)
	}
}

func TestStreamAuthenticationHasDeadlineAndReleasesSlot(t *testing.T) {
	s := &slowAuthStore{store: newStore(), entered: make(chan struct{}, 1), resume: make(chan struct{})}
	cfg := testConfig()
	cfg.RequestTimeout = 20 * time.Millisecond
	g := New(cfg, s, nil, nil)
	r := httptest.NewRequest("GET", "/api/v1/live/stream", nil)
	signIn(r, accessToken(t, s.users["owner"]))
	w := httptest.NewRecorder()
	g.streaming(auth.ScopeRead, func(http.ResponseWriter, *http.Request, auth.Principal) { t.Fatal("timed-out auth reached stream") })(w, r)
	if w.Code != 504 || len(g.streamAuth.slots) != 0 {
		t.Fatalf("stream auth was not bounded: status=%d slots=%d", w.Code, len(g.streamAuth.slots))
	}
}
