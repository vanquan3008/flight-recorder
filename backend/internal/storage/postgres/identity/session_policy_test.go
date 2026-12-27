package identity

import (
	"testing"
	"time"
)

func TestRefreshPolicyHonorsConfiguredAbsoluteAndIdleBounds(t *testing.T) {
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name                      string
		lifetime, remaining, want time.Duration
	}{
		{"short configured lifetime", time.Hour, time.Hour, time.Hour},
		{"long lifetime retains idle bound", 60 * 24 * time.Hour, 60 * 24 * time.Hour, 7 * 24 * time.Hour},
		{"absolute bound wins at rotation", 30 * 24 * time.Hour, time.Minute, time.Minute},
		{"shorter policy after restart", time.Hour, 30 * 24 * time.Hour, time.Hour},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := refreshExpiry(now, now.Add(test.remaining), test.lifetime); !got.Equal(now.Add(test.want)) {
				t.Fatalf("expiry %s, want %s", got, now.Add(test.want))
			}
		})
	}
}
