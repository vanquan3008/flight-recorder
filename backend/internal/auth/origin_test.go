package auth

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestOriginTravelsWithTheContext(t *testing.T) {
	if origin := OriginFrom(context.Background()); origin != (Origin{}) {
		t.Fatalf("origin without a request = %+v, want zero", origin)
	}
	ctx := WithOrigin(context.Background(), Origin{RequestID: "req-1", ClientIP: "203.0.113.7", UserAgent: "  curl/8.0  "})
	if origin := OriginFrom(ctx); origin != (Origin{RequestID: "req-1", ClientIP: "203.0.113.7", UserAgent: "curl/8.0"}) {
		t.Fatalf("origin = %+v", origin)
	}
}

func TestOriginBoundsTheUserAgentOnACharacterBoundary(t *testing.T) {
	agent := strings.Repeat("a", maxUserAgentBytes-1) + "é" + "tail"
	stored := OriginFrom(WithOrigin(context.Background(), Origin{UserAgent: agent})).UserAgent
	if len(stored) > maxUserAgentBytes || !utf8.ValidString(stored) || !strings.HasPrefix(agent, stored) {
		t.Fatalf("user agent kept %d bytes, valid=%t", len(stored), utf8.ValidString(stored))
	}
}

func TestOriginStoresOnlyValidUTF8(t *testing.T) {
	for agent, want := range map[string]string{
		"caf\xe9 browser": "caf\uFFFD browser", // Latin-1, short enough not to be cut
		"\xff" + strings.Repeat("a", 2*maxUserAgentBytes): "\uFFFD" + strings.Repeat("a", maxUserAgentBytes-len("\uFFFD")),
	} {
		if stored := OriginFrom(WithOrigin(context.Background(), Origin{UserAgent: agent})).UserAgent; stored != want {
			t.Errorf("user agent %q stored as %q, want %q", agent, stored, want)
		}
	}
}
