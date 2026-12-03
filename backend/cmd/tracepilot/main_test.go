package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthcheck(t *testing.T) {
	healthServer := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, _ *http.Request) {
		responseWriter.WriteHeader(http.StatusOK)
	}))
	defer healthServer.Close()
	t.Setenv("TRACEPILOT_HEALTHCHECK_URL", healthServer.URL)
	if exitCode := healthcheck(); exitCode != 0 {
		t.Fatalf("exit code = %d", exitCode)
	}
}

func TestHealthcheckRejectsUnreadyServer(t *testing.T) {
	healthServer := httptest.NewServer(http.HandlerFunc(func(responseWriter http.ResponseWriter, _ *http.Request) {
		responseWriter.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer healthServer.Close()
	t.Setenv("TRACEPILOT_HEALTHCHECK_URL", healthServer.URL)
	if exitCode := healthcheck(); exitCode == 0 {
		t.Fatal("expected non-zero exit code")
	}
}

func TestRunReportsMisuseWithExitCodeTwo(t *testing.T) {
	for name, args := range map[string][]string{
		"no sub-command":               nil,
		"unknown sub-command":          {"deploy"},
		"serve with an argument":       {"serve", "extra"},
		"migrate without an operation": {"migrate"},
	} {
		if code := run(args); code != 2 {
			t.Errorf("%s: exit code = %d, want 2", name, code)
		}
	}
	if code := run([]string{"version"}); code != 0 {
		t.Fatalf("version: exit code = %d, want 0", code)
	}
}
