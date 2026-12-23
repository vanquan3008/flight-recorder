package telemetry

import (
	"math"
	"testing"
	"time"
)

func TestRetentionAgeBoundsAndFallbacks(t *testing.T) {
	fallback := 30 * 24 * time.Hour
	if got := RetentionAge(nil, fallback); got != fallback {
		t.Fatalf("nil hours = %v, want %v", got, fallback)
	}
	if got := RetentionAge(nil, -time.Hour); got != 0 {
		t.Fatalf("negative fallback = %v, want 0", got)
	}
	for _, test := range []struct {
		name  string
		hours int32
		want  time.Duration
	}{
		{"zero indefinite", 0, 0},
		{"negative clamped", -7, 0},
		{"hours", 14, 14 * time.Hour},
		{"longest", int32(MaxRetentionHours), time.Duration(MaxRetentionHours) * time.Hour},
		{"overflow clamped", math.MaxInt32, time.Duration(MaxRetentionHours) * time.Hour},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := RetentionAge(&test.hours, fallback); got != test.want {
				t.Fatalf("RetentionAge(%d) = %v, want %v", test.hours, got, test.want)
			}
		})
	}
}

func TestRetentionDaysAndHoursRoundTrip(t *testing.T) {
	for _, test := range []struct {
		days, hours, want int32
		valid             bool
	}{
		{0, 1, 1, true}, {1, 0, 24, true}, {3, 12, 84, true}, {int32(MaxRetentionDays), 23, int32(MaxRetentionHours), true},
		{0, 0, 0, false}, {-1, 5, 0, false}, {1, -1, 0, false}, {1, 24, 0, false}, {int32(MaxRetentionDays) + 1, 0, 0, false},
		{math.MaxInt32, 23, 0, false},
	} {
		got, valid := RetentionHours(test.days, test.hours)
		if got != test.want || valid != test.valid {
			t.Errorf("RetentionHours(%d, %d) = %d, %t; want %d, %t", test.days, test.hours, got, valid, test.want, test.valid)
		}
		if days, hours := SplitRetention(&got); valid && (*days != test.days || hours != test.hours) {
			t.Errorf("SplitRetention(%d) = %d, %d", got, *days, hours)
		}
	}
	if days, hours := SplitRetention(nil); days != nil || hours != 0 {
		t.Errorf("an inherited policy has %v days, %d hours", days, hours)
	}
}

func TestCleanupCutoffIsAsFineAsThePolicy(t *testing.T) {
	now := time.Date(2026, 11, 19, 15, 45, 30, 0, time.FixedZone("ICT", 7*3600)) // 08:45:30 UTC
	for _, test := range []struct {
		age  time.Duration
		want time.Time
	}{
		{7 * 24 * time.Hour, time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)},
		{6 * time.Hour, time.Date(2026, 11, 19, 2, 0, 0, 0, time.UTC)},
		{36 * time.Hour, time.Date(2026, 11, 17, 20, 0, 0, 0, time.UTC)},
		{90 * time.Minute, time.Date(2026, 11, 19, 7, 0, 0, 0, time.UTC)},
	} {
		if got := CleanupCutoff(now, test.age); !got.Equal(test.want) || got.After(now.Add(-test.age)) {
			t.Errorf("CleanupCutoff(%v) = %v, want %v", test.age, got, test.want)
		}
	}
}
