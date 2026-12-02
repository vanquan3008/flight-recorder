package notification

import (
	"errors"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	minRetryDelay = 5 * time.Second
	baseRetryWait = 30 * time.Second
	maxRetryDelay = 15 * time.Minute
)

func baseRetryDelay(attempt int) time.Duration {
	if attempt <= 0 {
		return baseRetryWait
	}
	shift := min(attempt, 5)
	delay := baseRetryWait << shift
	if delay > maxRetryDelay {
		return maxRetryDelay
	}
	return delay
}

func parseRetryAfter(header string, now time.Time) (time.Duration, bool) {
	value := strings.TrimSpace(header)
	if value == "" {
		return 0, false
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		return clampDelay(time.Duration(seconds) * time.Second), true
	}
	if at, err := http.ParseTime(value); err == nil {
		return clampDelay(at.Sub(now)), true
	}
	return 0, false
}

func clampDelay(delay time.Duration) time.Duration {
	if delay < minRetryDelay {
		return minRetryDelay
	}
	if delay > maxRetryDelay {
		return maxRetryDelay
	}
	return delay
}

// retryDelay honors server Retry-After hints on throttling and otherwise uses
// capped exponential backoff with small positive jitter.
func retryDelay(attempt int, retryAfterHeader string, now time.Time) time.Duration {
	if hinted, ok := parseRetryAfter(retryAfterHeader, now); ok {
		return hinted
	}
	base := baseRetryDelay(attempt)
	jitterRange := int64(base / 10)
	if jitterRange <= 0 {
		return base
	}
	return clampDelay(base + time.Duration(rand.Int64N(jitterRange)))
}

func isPermanentFailure(status int, err error) bool {
	if errors.Is(err, errBlockedDestination) {
		return true
	}
	if status >= 400 && status < 500 {
		return status != http.StatusRequestTimeout && status != http.StatusTooManyRequests
	}
	return false
}
