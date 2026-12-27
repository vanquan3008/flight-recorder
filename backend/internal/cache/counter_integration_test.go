package cache

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/vanquan3008/tracepilot/internal/config"
)

func TestCounterIsSharedAndExpiresIntegration(t *testing.T) {
	address := os.Getenv("TRACEPILOT_REDIS_TEST_ADDRESS")
	if address == "" {
		t.Skip("set TRACEPILOT_REDIS_TEST_ADDRESS to a disposable Redis")
	}
	replicas := make([]Counter, 2)
	for index := range replicas {
		created, err := New(config.CacheConfig{Driver: config.CacheDriverRedis, Address: address}, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = created.Close() })
		replicas[index] = created.(Counter)
	}
	key := "counter-test:" + time.Now().Format(time.RFC3339Nano)
	var group sync.WaitGroup
	for index := range 100 {
		group.Go(func() {
			if _, _, err := replicas[index%2].Increment(context.Background(), key, 700*time.Millisecond); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	count, remaining, err := replicas[0].Increment(t.Context(), key, 700*time.Millisecond)
	if err != nil || count != 101 || remaining <= 0 || remaining > 700*time.Millisecond {
		t.Fatalf("count %d, remaining %s, error %v; want 101 within the window", count, remaining, err)
	}
	time.Sleep(800 * time.Millisecond)
	if count, _, err := replicas[1].Increment(t.Context(), key, time.Second); err != nil || count != 1 {
		t.Fatalf("after the window: count %d, error %v; want 1", count, err)
	}
}

func TestCounterReportsAnUnreachableRedis(t *testing.T) {
	broken := NewResilientCache(nil, nil, nil, false)
	if _, _, err := broken.Increment(t.Context(), "key", time.Minute); !errors.Is(err, ErrCounterUnavailable) {
		t.Fatalf("error = %v, want ErrCounterUnavailable", err)
	}
}

// One round trip per allowed request is the price of a limit shared between replicas.
func BenchmarkSharedCounterIntegration(b *testing.B) {
	address := os.Getenv("TRACEPILOT_REDIS_TEST_ADDRESS")
	if address == "" {
		b.Skip("set TRACEPILOT_REDIS_TEST_ADDRESS to a disposable Redis")
	}
	created, err := New(config.CacheConfig{Driver: config.CacheDriverRedis, Address: address}, nil)
	if err != nil {
		b.Fatal(err)
	}
	defer created.Close()
	counter := created.(Counter)
	for b.Loop() {
		if _, _, err := counter.Increment(b.Context(), "counter-bench", time.Minute); err != nil {
			b.Fatal(err)
		}
	}
}
