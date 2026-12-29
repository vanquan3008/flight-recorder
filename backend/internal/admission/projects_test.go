package admission

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestProjectBudgetLeavesRoomForOthersAndReleasesIdleKeys(t *testing.T) {
	budget := NewProjects(8)
	release, ok := budget.TryAcquire("busy", 4)
	if !ok {
		t.Fatal("first reservation refused")
	}
	if _, ok := budget.TryAcquire("busy", 1); ok {
		t.Fatal("one project took another project's capacity")
	}
	other, ok := budget.TryAcquire("other", 4)
	if !ok {
		t.Fatal("other project was starved")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, err := budget.Acquire(ctx, "busy", 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait was not bounded: %v", err)
	}
	release()
	other()
	if len(budget.used) != 0 {
		t.Fatal("idle projects retained")
	}
}

func TestProjectLimits(t *testing.T) {
	for _, test := range []struct {
		capacity, named, anonymous int64
	}{{8, 4, 8}, {3, 1, 3}, {1, 1, 1}} {
		budget := NewProjects(test.capacity)
		if named, anonymous := budget.Limit("project"), budget.Limit(""); named != test.named || anonymous != test.anonymous {
			t.Errorf("capacity %d: limits = %d and %d, want %d and %d", test.capacity, named, anonymous, test.named, test.anonymous)
		}
	}
}

func TestWaitingProjectIsWokenAndDoesNotBlockAnother(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budget := NewProjects(8)
		release, _ := budget.TryAcquire("busy", 4)
		waited := make(chan func(), 1)
		go func() {
			next, err := budget.Acquire(context.Background(), "busy", 4)
			if err != nil {
				t.Error(err)
			}
			waited <- next
		}()
		synctest.Wait()
		other, ok := budget.TryAcquire("other", 4)
		if !ok {
			t.Fatal("another project's queue blocked this one")
		}
		other()
		release()
		(<-waited)()
		if len(budget.used) != 0 {
			t.Fatal("idle projects retained")
		}
	})
}

func TestAcquireAboveTheLimitFailsWithoutWaiting(t *testing.T) {
	budget := NewProjects(8)
	if _, err := budget.Acquire(context.Background(), "project", 5); !errors.Is(err, errExceedsCapacity) {
		t.Fatalf("error = %v", err)
	}
	if _, ok := budget.TryAcquire("project", 5); ok {
		t.Fatal("more than the limit was acquired")
	}
	if len(budget.used) != 0 {
		t.Fatal("refused projects retained")
	}
}

func TestReleasingTwiceDoesNotRaiseTheLimit(t *testing.T) {
	budget := NewProjects(8)
	held, _ := budget.TryAcquire("project", 2)
	release, _ := budget.TryAcquire("project", 2)
	release()
	release()
	if _, ok := budget.TryAcquire("project", 3); ok {
		t.Fatal("a second release freed capacity someone else holds")
	}
	held()
	if len(budget.used) != 0 {
		t.Fatal("idle projects retained")
	}
}

func TestCanceledWaiterReleasesWaiterState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		budget := NewProjects(8)
		release, ok := budget.TryAcquire("busy", 4)
		if !ok {
			t.Fatal("initial acquire failed")
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := budget.Acquire(ctx, "busy", 4)
			done <- err
		}()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		budget.mu.Lock()
		waiters := len(budget.waiters)
		budget.mu.Unlock()
		if waiters != 0 {
			t.Fatalf("expected canceled waiter to be cleaned up, got %d", waiters)
		}
		release()
	})
}
