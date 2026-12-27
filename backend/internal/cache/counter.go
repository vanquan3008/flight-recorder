package cache

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"
)

// ErrCounterUnavailable reports that no shared counter can be reached, so the caller must count alone.
var ErrCounterUnavailable = errors.New("shared counter is unavailable")

// Counter counts events per key in fixed windows that every replica shares.
type Counter interface {
	// Increment adds one to key and returns the window's count and how long the window still lasts.
	Increment(ctx context.Context, key string, window time.Duration) (count int64, remaining time.Duration, err error)
}

// The expiry is set with the first event, in one step, so a key can never stay behind without one.
var incrementScript = redis.NewScript(`
local count = redis.call('INCR', KEYS[1])
if count == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end
return {count, redis.call('PTTL', KEYS[1])}`)

func (r *RedisCache) Increment(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	if r == nil || r.client == nil {
		return 0, 0, ErrCounterUnavailable
	}
	result, err := incrementScript.Run(ctx, r.client, []string{key}, window.Milliseconds()).Int64Slice()
	if err != nil {
		return 0, 0, err
	}
	if len(result) != 2 {
		return 0, 0, errors.New("redis counter returned an unexpected reply")
	}
	return result[0], time.Duration(max(result[1], 0)) * time.Millisecond, nil
}

// Increment counts in Redis behind the circuit breaker. There is no memory fallback: a count that
// only this process sees is not a shared one, so the caller decides what to do without it.
func (r *ResilientCache) Increment(ctx context.Context, key string, window time.Duration) (int64, time.Duration, error) {
	if !r.shouldAttemptRedis() {
		return 0, 0, ErrCounterUnavailable
	}
	count, remaining, err := r.redis.Increment(ctx, key, window)
	if err != nil {
		r.onFailure(ctx, "increment", key, err)
		return 0, 0, err
	}
	r.onSuccess()
	return count, remaining, nil
}
