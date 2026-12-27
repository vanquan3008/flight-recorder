package pipeline

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vanquan3008/tracepilot/internal/domain/telemetry"
)

func TestShutdownReleasesPendingProjectBeforeBlockedStoreReturns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		pipe := New(Config{QueueSize: 8, QueueMaxBytes: 1 << 20, BatchSize: 1, Workers: 1,
			EnqueueTimeout: time.Second, BatchTimeout: time.Minute, FlushInterval: time.Second},
			func(context.Context, []telemetry.Event) error {
				<-release
				return nil
			}, nil)
		pipe.Start()
		submit := func() <-chan error {
			done := make(chan error, 1)
			go func() {
				_, _, err := pipe.Submit(context.Background(), []telemetry.Event{{ProjectID: "p"}})
				done <- err
			}()
			synctest.Wait()
			return done
		}
		active, pending := submit(), submit()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := pipe.Shutdown(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("shutdown = %v", err)
		}
		synctest.Wait()
		select {
		case err := <-pending:
			if !errors.Is(err, context.Canceled) {
				t.Errorf("pending submit = %v", err)
			}
		default:
			t.Error("pending submit still waiting for the active store")
		}
		close(release)
		<-active
		if err := pipe.Shutdown(context.Background()); err != nil || pipe.inflightEvents.Load() != 0 {
			t.Errorf("drain = %v, inflight = %d", err, pipe.inflightEvents.Load())
		}
	})
}

func TestSlowProjectDoesNotBlockLaterBatches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		started := make(chan struct{}, 4)
		pipe := New(Config{QueueSize: 16, QueueMaxBytes: 1 << 20, BatchSize: 1, Workers: 2, EnqueueTimeout: time.Second, BatchTimeout: time.Minute, FlushInterval: time.Second},
			func(ctx context.Context, events []telemetry.Event) error {
				if events[0].ProjectID == "slow" {
					started <- struct{}{}
					select {
					case <-release:
					case <-ctx.Done():
						return ctx.Err()
					}
				}
				return nil
			}, nil)
		pipe.Start()
		slow := make(chan error, 1)
		go func() {
			_, _, err := pipe.Submit(context.Background(), []telemetry.Event{
				{ProjectID: "slow"}, {ProjectID: "slow"}, {ProjectID: "slow"}, {ProjectID: "slow"},
			})
			slow <- err
		}()
		synctest.Wait()
		if len(started) != 2 || pipe.waiting.Load() != 2 {
			t.Errorf("active slow writes=%d, pending=%d", len(started), pipe.waiting.Load())
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		n, _, err := pipe.Submit(ctx, []telemetry.Event{{ProjectID: "healthy"}})
		if err != nil || n != 1 {
			t.Errorf("healthy batch persisted=%d, error=%v", n, err)
		}
		close(release)
		if err := <-slow; err != nil {
			t.Error(err)
		}
		if err := pipe.Shutdown(context.Background()); err != nil {
			t.Error(err)
		}
		if pipe.waiting.Load() != 0 || pipe.inflightEvents.Load() != 0 {
			t.Error("reservations remained after drain")
		}
	})
}

func TestDenseInvalidEventsResumeBatchingForValidTail(t *testing.T) {
	for _, invalid := range []int{32, 64} {
		calls, committed := 0, 0
		pipe := New(Config{QueueSize: 128, QueueMaxBytes: 1 << 20, BatchSize: 64, Workers: 1, EnqueueTimeout: time.Second, BatchTimeout: time.Second, FlushInterval: time.Second}, func(_ context.Context, events []telemetry.Event) error {
			calls++
			for _, event := range events {
				if event.ID == "bad" {
					return telemetry.ErrInvalidEvent
				}
			}
			committed += len(events)
			return nil
		}, nil)
		events := make([]telemetry.Event, 64)
		for i := range invalid {
			events[i].ID = "bad"
		}
		pipe.Start()
		n, rejected, err := pipe.Submit(context.Background(), events)
		if shutdownErr := pipe.Shutdown(context.Background()); shutdownErr != nil {
			t.Fatal(shutdownErr)
		}
		if err != nil || rejected != invalid || n != 64-invalid || committed != n || calls > invalid+12 {
			t.Fatalf("invalid=%d persisted=%d committed=%d rejected=%d calls=%d err=%v", invalid, n, committed, rejected, calls, err)
		}
	}
}
