package telemetry

import (
	"math"
	"time"
)

const (
	hoursPerDay = 24
	// MaxRetentionHours is the longest policy a duration can hold: MaxRetentionDays and 23 hours.
	MaxRetentionHours = math.MaxInt64 / int64(time.Hour)
	MaxRetentionDays  = MaxRetentionHours / hoursPerDay
)

// RetentionAge returns how long a project keeps telemetry. A project without its own hours inherits
// the fallback, and 0 keeps telemetry indefinitely.
func RetentionAge(hours *int32, fallback time.Duration) time.Duration {
	if hours == nil {
		return max(fallback, 0)
	}
	return time.Duration(min(max(int64(*hours), 0), MaxRetentionHours)) * time.Hour
}

// RetentionHours joins the days and hours of a policy. It reports false unless hours is a part of a
// day and the policy lasts between one hour and the longest supported one.
func RetentionHours(days, hours int32) (int32, bool) {
	if days < 0 || int64(days) > MaxRetentionDays || hours < 0 || hours >= hoursPerDay || days+hours == 0 {
		return 0, false
	}
	return days*hoursPerDay + hours, true
}

// SplitRetention is the reverse of RetentionHours. An inherited policy has no days.
func SplitRetention(total *int32) (days *int32, hours int32) {
	if total == nil {
		return nil, 0
	}
	whole := *total / hoursPerDay
	return &whole, *total % hoursPerDay
}

// CleanupCutoff returns the time before which telemetry of this age is deleted. A policy of whole days
// deletes by UTC day, so a project costs one delete per table and day; one with odd hours deletes by
// the hour. Reads apply the exact age either way.
func CleanupCutoff(now time.Time, age time.Duration) time.Time {
	step := time.Hour
	if age%(hoursPerDay*time.Hour) == 0 {
		step = hoursPerDay * time.Hour
	}
	return now.UTC().Add(-age).Truncate(step)
}
