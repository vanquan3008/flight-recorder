package logs

import (
	"testing"
	"time"
)

func TestHistogramStepKeepsTheBarsFewAndRound(t *testing.T) {
	const day = 24 * time.Hour
	for length, want := range map[time.Duration]time.Duration{
		0: time.Second, 15 * time.Minute: 15 * time.Second, time.Hour: time.Minute, time.Hour + 1: 2 * time.Minute,
		day: 30 * time.Minute, 7 * day: 3 * time.Hour, 30 * day: 12 * time.Hour, 31 * day: day,
		60 * day: day, 60*day + 1: 2 * day, 120 * day: 2 * day, 365 * day: 7 * day,
	} {
		if got := histogramStep(length); got != want || length > got*maxHistogramBars {
			t.Errorf("histogramStep(%v) = %v, want %v", length, got, want)
		}
	}
}
