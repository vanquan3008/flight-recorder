package middleware

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeCounter struct {
	counts map[string]int64
	err    error
	calls  int
}

func (counter *fakeCounter) Increment(ctx context.Context, key string, _ time.Duration) (int64, time.Duration, error) {
	counter.calls++
	if counter.err != nil {
		return 0, 0, counter.err
	}
	if ctx.Err() != nil {
		return 0, 0, ctx.Err()
	}
	counter.counts[key]++
	return counter.counts[key], 40 * time.Second, nil
}

func TestReplicasShareOneLimit(t *testing.T) {
	counter := &fakeCounter{counts: map[string]int64{}}
	first := NewRequestRateLimiter(time.Minute).WithShared(counter)
	second := NewRequestRateLimiter(time.Minute).WithShared(counter)
	allowed := 0
	for range 10 {
		for _, replica := range []*RequestRateLimiter{first, second} {
			if ok, _ := replica.Allow(t.Context(), "login:ann@example.com", 6, time.Now()); ok {
				allowed++
			}
		}
	}
	if allowed != 6 {
		t.Fatalf("two replicas allowed %d requests, want 6", allowed)
	}
	if ok, wait := second.Allow(t.Context(), "login:ann@example.com", 100, time.Now()); ok && wait != 0 {
		t.Fatalf("an allowed request must not wait, got %s", wait)
	}
	for key := range counter.counts {
		if strings.Contains(key, "ann") {
			t.Fatalf("the shared key reveals the client: %s", key)
		}
	}
}

func TestRefusedClientDoesNotReachTheSharedCounter(t *testing.T) {
	counter := &fakeCounter{counts: map[string]int64{}}
	limiter := NewRequestRateLimiter(time.Minute).WithShared(counter)
	for range 50 {
		limiter.Allow(t.Context(), "query:10.0.0.1", 3, time.Now())
	}
	if counter.calls != 3 {
		t.Fatalf("shared counter was called %d times, want 3", counter.calls)
	}
}

func TestLimitHoldsPerReplicaWithoutTheSharedCounter(t *testing.T) {
	limiter := NewRequestRateLimiter(time.Minute).WithShared(&fakeCounter{err: errors.New("redis is down")})
	allowed := 0
	for range 10 {
		if ok, _ := limiter.Allow(t.Context(), "query:10.0.0.1", 4, time.Now()); ok {
			allowed++
		}
	}
	if allowed != 4 {
		t.Fatalf("allowed %d requests, want this replica's own 4", allowed)
	}
}

func TestSharedRefusalSaysWhenToRetryAndIgnoresTheClientHangingUp(t *testing.T) {
	counter := &fakeCounter{counts: map[string]int64{sharedLimitKey("query:10.0.0.1"): 9}}
	limiter := NewRequestRateLimiter(time.Minute).WithShared(counter)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if ok, wait := limiter.Allow(ctx, "query:10.0.0.1", 5, time.Now()); ok || wait != 40*time.Second {
		t.Fatalf("allowed %t, wait %s; want refused for 40s", ok, wait)
	}
}
