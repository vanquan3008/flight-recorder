package access

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vanquan3008/tracepilot/internal/auth"
)

func TestOnePersonRunsOneExportAtATime(t *testing.T) {
	guard := &Guard{}
	started, finish := make(chan struct{}), make(chan struct{})
	export := guard.oneExportEach(func(responseWriter http.ResponseWriter, _ *http.Request, _ auth.Principal) {
		started <- struct{}{}
		<-finish
	})
	run := func(method, user string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		export(response, httptest.NewRequest(method, "/api/v1/logs/export", nil), auth.Principal{UserID: user})
		return response
	}
	first := make(chan *httptest.ResponseRecorder)
	go func() { first <- run(http.MethodGet, "ann") }()
	<-started
	if second := run(http.MethodGet, "ann"); second.Code != http.StatusTooManyRequests || !strings.Contains(second.Body.String(), "EXPORT_RUNNING") || second.Header().Get("Retry-After") == "" {
		t.Fatalf("a second export by the same person: %d %s", second.Code, second.Body)
	}
	other := make(chan *httptest.ResponseRecorder)
	go func() { other <- run(http.MethodGet, "lan") }()
	<-started // somebody else is not held back
	close(finish)
	<-first
	<-other
	go func() { <-started }()
	if again := run(http.MethodGet, "ann"); again.Code != http.StatusOK {
		t.Fatalf("after the first finished: %d", again.Code)
	}

	// HEAD matches a GET route; it would write the audit entry and run every query for no body.
	if head := run(http.MethodHead, "ann"); head.Code != http.StatusMethodNotAllowed {
		t.Fatalf("HEAD: %d", head.Code)
	}
	old := httptest.NewRequest(http.MethodGet, "/api/v1/logs/export", nil)
	old.ProtoMajor, old.ProtoMinor = 1, 0
	response := httptest.NewRecorder()
	export(response, old, auth.Principal{UserID: "ann"})
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("HTTP/1.0: %d", response.Code)
	}
}
