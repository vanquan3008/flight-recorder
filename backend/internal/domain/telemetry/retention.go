package telemetry

import (
	"math"
	"time"
)

const MaxRetentionDays = math.MaxInt64 / int64(24*time.Hour)

func RetentionAge(days *int32, fallback time.Duration) time.Duration {
	if days == nil {
		return max(fallback, 0)
	}
	if *days <= 0 {
		return 0
	}
	if int64(*days) > MaxRetentionDays {
		return time.Duration(MaxRetentionDays) * 24 * time.Hour
	}
	return time.Duration(*days) * 24 * time.Hour
}
