package metrics

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestHTTPAuthCacheAndGateMetrics(t *testing.T) {
	registry := New("test", "commit", "time")
	registry.ObserveHTTPRequest("GET", "/api/v1/projects", http.StatusOK, 15*time.Millisecond)
	registry.ObserveHTTPRequest("", "", http.StatusAccepted, -time.Millisecond)
	registry.ObserveAuthCache("token", "hit")
	registry.ObserveAuthCache("", "")
	registry.ObserveGateWait("query", 20*time.Millisecond)
	registry.ObserveGateWait("", -time.Millisecond)
	registry.IncGateActive("query")
	registry.IncGateActive("")
	registry.DecGateActive("query")

	body := scrape(t, registry)
	for _, want := range []string{
		`tracepilot_http_requests_total{method="GET",route="/api/v1/projects",status="200"} 1`,
		`tracepilot_http_requests_total{method="UNKNOWN",route="unknown",status="202"} 1`,
		`tracepilot_http_request_duration_seconds_count{method="GET",route="/api/v1/projects"} 1`,
		`tracepilot_auth_cache_requests_total{kind="token",result="hit"} 1`,
		`tracepilot_auth_cache_requests_total{kind="other",result="other"} 1`,
		`tracepilot_concurrency_gate_wait_seconds_count{gate="query"} 1`,
		`tracepilot_concurrency_gate_wait_seconds_count{gate="default"} 1`,
		`tracepilot_concurrency_gate_active_slots{gate="query"} 0`,
		`tracepilot_concurrency_gate_active_slots{gate="default"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("missing %q:\n%s", want, body)
		}
	}
}
