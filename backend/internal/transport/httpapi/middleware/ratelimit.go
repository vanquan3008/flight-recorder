package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/vanquan3008/tracepilot/internal/transport/httpapi/render"
)

const (
	maxRateLimitClients = 4096
	// sharedCountTimeout bounds what a slow shared counter can add to a request.
	sharedCountTimeout = 100 * time.Millisecond
)

// SharedCounter counts a key across every replica in fixed windows.
type SharedCounter interface {
	Increment(ctx context.Context, key string, window time.Duration) (count int64, remaining time.Duration, err error)
}

type rateLimitBucket struct {
	startedAt time.Time
	count     int
}

// RequestRateLimiter is a bounded fixed-window limiter. Alone it counts what this process serves. With
// a shared counter the limit holds across replicas, and the process keeps its own count for the time
// the counter cannot be reached.
type RequestRateLimiter struct {
	mu      sync.Mutex
	window  time.Duration
	clients map[string]rateLimitBucket
	shared  SharedCounter
}

// NewRequestRateLimiter creates a new rate limiter with the given window duration.
func NewRequestRateLimiter(window time.Duration) *RequestRateLimiter {
	if window <= 0 {
		window = time.Minute
	}
	return &RequestRateLimiter{window: window, clients: make(map[string]rateLimitBucket)}
}

// WithShared makes the limit hold across every replica that uses the same counter.
func (limiter *RequestRateLimiter) WithShared(counter SharedCounter) *RequestRateLimiter {
	limiter.shared = counter
	return limiter
}

// Allow counts a request for key and reports whether it is within the limit, or how long to wait. The
// process's own count comes first: a client it already refuses costs the shared counter nothing.
func (limiter *RequestRateLimiter) Allow(ctx context.Context, key string, limit int, now time.Time) (bool, time.Duration) {
	allowed, wait := limiter.allowLocally(key, limit, now)
	if !allowed || limiter.shared == nil {
		return allowed, wait
	}
	// A client that hangs up must not look like a failing counter, so its cancellation stops here.
	countContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), sharedCountTimeout)
	defer cancel()
	count, remaining, err := limiter.shared.Increment(countContext, sharedLimitKey(key), limiter.window)
	if err != nil || count <= int64(limit) {
		return true, 0
	}
	return false, remaining
}

// sharedLimitKey hides the client address or email a key contains from the shared store and its logs.
func sharedLimitKey(key string) string {
	digest := sha256.Sum256([]byte(key))
	return "rate_limit:" + hex.EncodeToString(digest[:16])
}

func (limiter *RequestRateLimiter) allowLocally(key string, limit int, now time.Time) (bool, time.Duration) {
	if limit <= 0 {
		return false, limiter.window
	}
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	if bucket, exists := limiter.clients[key]; exists && now.Sub(bucket.startedAt) < limiter.window {
		if bucket.count >= limit {
			return false, limiter.window - now.Sub(bucket.startedAt)
		}
		bucket.count++
		limiter.clients[key] = bucket
		return true, 0
	}
	if len(limiter.clients) >= maxRateLimitClients {
		limiter.evictOldest(now)
	}
	limiter.clients[key] = rateLimitBucket{startedAt: now, count: 1}
	return true, 0
}

func (limiter *RequestRateLimiter) evictOldest(now time.Time) {
	for key, bucket := range limiter.clients {
		if now.Sub(bucket.startedAt) >= limiter.window {
			delete(limiter.clients, key)
		}
	}
	if len(limiter.clients) >= maxRateLimitClients {
		threshold := now.Add(-limiter.window / 2)
		evicted := 0
		for key, bucket := range limiter.clients {
			if bucket.startedAt.Before(threshold) {
				delete(limiter.clients, key)
				evicted++
				if evicted >= maxRateLimitClients/4 {
					break
				}
			}
		}
		if len(limiter.clients) >= maxRateLimitClients {
			for key := range limiter.clients {
				delete(limiter.clients, key)
				evicted++
				if evicted >= maxRateLimitClients/4 {
					break
				}
			}
		}
	}
}

// ClientKeys returns a copy of the active rate limiter keys for inspection.
func (limiter *RequestRateLimiter) ClientKeys() []string {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	keys := make([]string, 0, len(limiter.clients))
	for key := range limiter.clients {
		keys = append(keys, key)
	}
	return keys
}

// RetryAfterSeconds calculates the Retry-After header string.
func RetryAfterSeconds(wait time.Duration) string {
	seconds := int(math.Ceil(wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	return strconv.Itoa(seconds)
}

// RateLimit creates an HTTP middleware that limits request rates according to key and limit resolution.
func RateLimit(limiter *RequestRateLimiter, keyResolver func(*http.Request) (string, int)) func(http.Handler) http.Handler {
	return func(nextHandler http.Handler) http.Handler {
		return http.HandlerFunc(func(responseWriter http.ResponseWriter, request *http.Request) {
			if keyResolver == nil {
				nextHandler.ServeHTTP(responseWriter, request)
				return
			}
			key, limit := keyResolver(request)
			if limit <= 0 {
				nextHandler.ServeHTTP(responseWriter, request)
				return
			}
			allowed, retryAfter := limiter.Allow(request.Context(), key, limit, time.Now())
			if !allowed {
				responseWriter.Header().Set("Retry-After", RetryAfterSeconds(retryAfter))
				render.WriteAPIError(responseWriter, http.StatusTooManyRequests, "RATE_LIMITED", "request rate limit exceeded")
				return
			}
			nextHandler.ServeHTTP(responseWriter, request)
		})
	}
}
