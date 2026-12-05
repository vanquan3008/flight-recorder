package telemetry

import (
	"math"
	"testing"
	"time"
)

func TestRetentionAgeBoundsAndFallbacks(t *testing.T) {
	fallback := 30 * 24 * time.Hour
	if got := RetentionAge(nil, fallback); got != fallback {
		t.Fatalf("nil days = %v, want %v", got, fallback)
	}
	if got := RetentionAge(nil, -time.Hour); got != 0 {
		t.Fatalf("negative fallback = %v, want 0", got)
	}

	for _, test := range []struct {
		name string
		days int32
		want time.Duration
	}{
		{"zero indefinite", 0, 0},
		{"negative clamped", -7, 0},
		{"positive days", 14, 14 * 24 * time.Hour},
		{"overflow clamped", math.MaxInt32, time.Duration(MaxRetentionDays) * 24 * time.Hour},
	} {
		t.Run(test.name, func(t *testing.T) {
			days := test.days
			if got := RetentionAge(&days, fallback); got != test.want {
				t.Fatalf("RetentionAge(%d) = %v, want %v", test.days, got, test.want)
			}
		})
	}
}
