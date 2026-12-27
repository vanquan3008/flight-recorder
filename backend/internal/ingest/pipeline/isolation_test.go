package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func TestWorkerReusesBatchWithoutMixingEnvironments(t *testing.T) {
	var mu sync.Mutex
	var writes []string
	pipe := New(Config{QueueSize: 16, QueueMaxBytes: 1 << 20, BatchSize: 3, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Second, FlushInterval: time.Second},
		func(_ context.Context, events []telemetry.Event) error {
			mu.Lock()
			defer mu.Unlock()
			var ids string
			for _, event := range events {
				ids += event.ID
			}
			writes = append(writes, events[0].EnvironmentID+":"+ids)
			return nil
		}, nil)
	pipe.Start()
	defer func() { _ = pipe.Shutdown(context.Background()) }()
	events := []telemetry.Event{
		{ID: "a", EnvironmentID: "prod"}, {ID: "b", EnvironmentID: "prod"}, {ID: "c", EnvironmentID: "prod"},
		{ID: "d", EnvironmentID: "prod"}, {ID: "e", EnvironmentID: "prod"}, {ID: "f", EnvironmentID: "test"},
	}
	if n, rejected, err := pipe.Submit(context.Background(), events); err != nil || n != len(events) || rejected != 0 {
		t.Fatalf("submit = (%d, %d, %v)", n, rejected, err)
	}
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(writes)
	if !slices.Equal(writes, []string{"prod:abc", "prod:de", "test:f"}) {
		t.Fatalf("unexpected batches: %v", writes)
	}
}

func TestFailedScopeDoesNotDelayOrRetryAHealthyScope(t *testing.T) {
	release := make(chan struct{})
	var healthyCalls atomic.Int64
	pipe := New(Config{QueueSize: 16, QueueMaxBytes: 1 << 20, BatchSize: 2, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Second, FlushInterval: time.Second},
		func(ctx context.Context, events []telemetry.Event) error {
			if len(events) != 1 {
				t.Error("scopes were mixed in storage")
			}
			if events[0].ProjectID == "healthy" {
				healthyCalls.Add(1)
				return nil
			}
			select {
			case <-release:
			case <-ctx.Done():
			}
			return errors.New("failed project")
		}, nil)
	pipe.Start()
	t.Cleanup(func() { close(release); _ = pipe.Shutdown(context.Background()) })
	bad := make(chan error, 1)
	go func() {
		_, _, err := pipe.Submit(context.Background(), []telemetry.Event{{ProjectID: "failed"}})
		bad <- err
	}()
	good := make(chan error, 1)
	go func() {
		_, _, err := pipe.Submit(context.Background(), []telemetry.Event{{ProjectID: "healthy"}})
		good <- err
	}()
	select {
	case err := <-good:
		if err != nil || healthyCalls.Load() != 1 {
			t.Fatalf("healthy scope: calls=%d, %v", healthyCalls.Load(), err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("healthy scope waited behind the failing scope")
	}
}

func TestLargeRequestContinuesAfterTheInitialAdmissionDeadline(t *testing.T) {
	pipe := New(Config{QueueSize: 4, QueueMaxBytes: 1 << 20, BatchSize: 2, Workers: 1, EnqueueTimeout: 10 * time.Millisecond, BatchTimeout: time.Second, FlushInterval: time.Millisecond},
		func(context.Context, []telemetry.Event) error { time.Sleep(25 * time.Millisecond); return nil }, nil)
	pipe.Start()
	defer func() { _ = pipe.Shutdown(context.Background()) }()
	events := make([]telemetry.Event, 7)
	for index := range events {
		events[index].ProjectID = "large"
	}
	persisted, rejected, err := pipe.Submit(context.Background(), events)
	if err != nil || persisted != 7 || rejected != 0 {
		t.Fatalf("large request could not make progress: %d, %d, %v", persisted, rejected, err)
	}
}

func TestSplitRequestGetsItsLongerWindowAfterWaitingForTheFirstPart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		// The first part waits 100ms for space, longer than the whole window of the parts after it.
		pipe := New(Config{QueueSize: 2, QueueMaxBytes: 1 << 20, BatchSize: 1, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: 20 * time.Millisecond, FlushInterval: time.Millisecond},
			func(_ context.Context, events []telemetry.Event) error {
				if events[0].ID == "slow" {
					time.Sleep(100 * time.Millisecond)
				} else {
					time.Sleep(15 * time.Millisecond)
				}
				return nil
			}, nil)
		pipe.Start()
		blocking := make(chan error, 1)
		go func() {
			_, _, err := pipe.Submit(context.Background(), []telemetry.Event{{ID: "slow"}, {}, {}})
			blocking <- err
		}()
		synctest.Wait()
		persisted, _, err := pipe.Submit(context.Background(), make([]telemetry.Event, 4))
		if err != nil || persisted != 4 {
			t.Errorf("split request = %d, %v; want all 4 persisted", persisted, err)
		}
		if err := <-blocking; err != nil {
			t.Error(err)
		}
		if err := pipe.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
	})
}

func TestStorageOutageIsReportedOnce(t *testing.T) {
	outage := errors.New("storage down")
	pipe := New(Config{QueueSize: 1024, QueueMaxBytes: 1 << 20, BatchSize: 64, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Second, FlushInterval: time.Millisecond},
		func(context.Context, []telemetry.Event) error { return outage }, nil)
	pipe.Start()
	defer func() { _ = pipe.Shutdown(context.Background()) }()
	_, _, err := pipe.Submit(context.Background(), make([]telemetry.Event, 64))
	if !errors.Is(err, outage) || strings.Count(err.Error(), outage.Error()) != 1 {
		t.Fatalf("64 events failing together reported %d errors", strings.Count(err.Error(), outage.Error()))
	}
}

func TestShutdownCancelsPendingSplitRequestAdmission(t *testing.T) {
	started := make(chan struct{}, 1)
	pipe := New(Config{QueueSize: 4, QueueMaxBytes: 1 << 20, BatchSize: 2, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Minute, FlushInterval: time.Millisecond},
		func(ctx context.Context, _ []telemetry.Event) error {
			started <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}, nil)
	pipe.Start()
	done := make(chan error, 1)
	go func() {
		events := make([]telemetry.Event, 7)
		for index := range events {
			events[index].ProjectID = "large"
		}
		_, _, err := pipe.Submit(context.Background(), events)
		done <- err
	}()
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	before := time.Now()
	_ = pipe.Shutdown(ctx)
	if time.Since(before) > time.Second {
		t.Fatal("shutdown waited for admission's long timeout")
	}
	select {
	case err := <-done:
		if !errors.Is(err, ErrUnavailable) || errors.Is(err, ErrOverloaded) {
			t.Fatalf("split request = %v, want ErrUnavailable without overload", err)
		}
	case <-time.After(time.Second):
		t.Fatal("split request did not stop")
	}
}

func TestInvalidEventIsIsolatedFromItsBatch(t *testing.T) {
	var mutex sync.Mutex
	stored := []string{}
	storeCalls := 0
	ingestionPipeline := New(Config{QueueSize: 16, QueueMaxBytes: 1 << 20, BatchSize: 8, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Second, FlushInterval: 50 * time.Millisecond},
		func(_ context.Context, events []telemetry.Event) error {
			mutex.Lock()
			defer mutex.Unlock()
			storeCalls++
			for _, event := range events {
				if event.ID == "bad" {
					return fmt.Errorf("insert event batch: %w", telemetry.ErrInvalidEvent)
				}
			}
			for _, event := range events {
				stored = append(stored, event.ID)
			}
			return nil
		}, nil)
	ingestionPipeline.Start()
	defer func() { _ = ingestionPipeline.Shutdown(context.Background()) }()

	events := []telemetry.Event{{ID: "a"}, {ID: "b"}, {ID: "c"}, {ID: "bad"}, {ID: "d"}, {ID: "e"}, {ID: "f"}, {ID: "g"}}
	persisted, rejected, submitError := ingestionPipeline.Submit(context.Background(), events)
	if submitError != nil || persisted != 7 || rejected != 1 {
		t.Fatalf("persisted=%d rejected=%d error=%v, want 7, 1 and no retryable error", persisted, rejected, submitError)
	}

	mutex.Lock()
	defer mutex.Unlock()
	slices.Sort(stored)
	if want := []string{"a", "b", "c", "d", "e", "f", "g"}; !slices.Equal(stored, want) {
		t.Fatalf("stored %v, want %v", stored, want)
	}
	// Halving 8 -> 4 -> 2 -> 1 takes at most 7 calls; retrying invalid content
	// would multiply that by the retry count.
	if storeCalls > 7 {
		t.Fatalf("store called %d times; invalid content was retried", storeCalls)
	}
}

func TestEstimateEventBytesProducesProportionalEstimates(t *testing.T) {
	small := telemetry.Event{
		ID:          "small-id",
		ServiceName: "frontend",
		Operation:   "GET /home",
	}
	large := telemetry.Event{
		ID:           "large-id",
		ServiceName:  "payment-service",
		Operation:    "POST /checkout",
		ErrorMessage: string(make([]byte, 4096)),
		Attributes: map[string]any{
			"http.headers": "Bearer token...",
			"retry_count":  3,
		},
	}

	smallSize := estimateEventBytes(small)
	largeSize := estimateEventBytes(large)

	if smallSize < 256 {
		t.Fatalf("small size estimate %d should include envelope base", smallSize)
	}
	if largeSize <= smallSize+4096 {
		t.Fatalf("large size estimate %d should account for 4KB payload", largeSize)
	}
}

func TestEstimateEventBytesCountsTheStacktrace(t *testing.T) {
	without := estimateEventBytes(telemetry.Event{})
	if with := estimateEventBytes(telemetry.Event{Stacktrace: strings.Repeat("x", 64<<10)}); with != without+(64<<10) {
		t.Fatalf("a 64 KiB stack trace added %d bytes", with-without)
	}
}

func TestEstimateEventBytesKeepsValidDeepAndUnknownValuesSmall(t *testing.T) {
	nested := map[string]any{"leaf": "value"}
	for depth := range 16 {
		if depth%2 == 0 {
			nested = map[string]any{"child": nested}
		} else {
			nested = map[string]any{"list": []any{nested}}
		}
	}
	event := telemetry.Event{
		ID:          "deep-id",
		ServiceName: "checkout",
		Attributes: map[string]any{
			"nested":  nested,
			"unknown": struct{ Value int }{Value: 1},
			"floats":  []float64{1, 2, 3},
		},
		LogBody: struct{}{},
	}

	if size := estimateEventBytes(event); size <= 0 || size > 4096 {
		t.Fatalf("estimate %d must stay within the queue budget for a valid event", size)
	}
}
