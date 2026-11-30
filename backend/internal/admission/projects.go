// Package admission bounds concurrent work without retaining idle project IDs.
package admission

import (
	"context"
	"errors"
	"sync"
)

type Projects struct {
	mu       sync.Mutex
	limit    int64
	capacity int64
	used     map[string]int64
	changed  chan struct{}
}

// NewProjects leaves half the shared capacity available to other projects.
func NewProjects(capacity int64) *Projects {
	return &Projects{limit: max(1, capacity/2), capacity: capacity, used: make(map[string]int64), changed: make(chan struct{})}
}

func (budget *Projects) Limit(project string) int64 {
	if project == "" {
		return budget.capacity
	}
	return budget.limit
}

func (budget *Projects) TryAcquire(project string, weight int64) (func(), bool) {
	budget.mu.Lock()
	defer budget.mu.Unlock()
	return budget.tryAcquire(project, weight)
}

func (budget *Projects) tryAcquire(project string, weight int64) (func(), bool) {
	if weight > budget.Limit(project)-budget.used[project] {
		return nil, false
	}
	budget.used[project] += weight
	return func() {
		budget.mu.Lock()
		budget.used[project] -= weight
		if budget.used[project] == 0 {
			delete(budget.used, project)
		}
		close(budget.changed)
		budget.changed = make(chan struct{})
		budget.mu.Unlock()
	}, true
}

func (budget *Projects) Acquire(ctx context.Context, project string, weight int64) (func(), error) {
	if weight > budget.Limit(project) {
		return nil, errors.New("request exceeds project capacity")
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		budget.mu.Lock()
		release, allowed := budget.tryAcquire(project, weight)
		changed := budget.changed
		budget.mu.Unlock()
		if allowed {
			return release, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}
