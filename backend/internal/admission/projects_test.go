package admission

import (
	"context"
	"testing"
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
	if _, err := budget.Acquire(ctx, "busy", 1); err == nil {
		t.Fatal("wait was not bounded")
	}
	release()
	other()
	if len(budget.used) != 0 {
		t.Fatal("idle projects retained")
	}
}
