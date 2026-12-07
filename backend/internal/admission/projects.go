// Package admission bounds concurrent work without retaining idle project IDs.
package admission

import (
	"context"
	"errors"
	"sync"
)

var errExceedsCapacity = errors.New("request exceeds project capacity")

// Projects divides one capacity between projects, so that a busy one cannot starve the rest. It caps
// each project's share only: the caller still guards the capacity itself.
type Projects struct {
	limit    int64
	capacity int64

	mu      sync.Mutex
	used    map[string]int64
	changed chan struct{} // closed and replaced whenever a share is released
}

// NewProjects leaves half the shared capacity available to other projects.
func NewProjects(capacity int64) *Projects {
	return &Projects{limit: max(1, capacity/2), capacity: capacity, used: make(map[string]int64), changed: make(chan struct{})}
}

// Limit is the most a project can hold at once. Work without a project may use the whole capacity.
func (budget *Projects) Limit(project string) int64 {
	if project == "" {
		return budget.capacity
	}
	return budget.limit
}

// TryAcquire takes weight from the project's share without waiting. release gives it back; calling it
// again does nothing.
func (budget *Projects) TryAcquire(project string, weight int64) (release func(), acquired bool) {
	budget.mu.Lock()
	defer budget.mu.Unlock()
	return budget.tryAcquire(project, weight)
}

func (budget *Projects) tryAcquire(project string, weight int64) (func(), bool) {
	if weight > budget.Limit(project)-budget.used[project] {
		return nil, false
	}
	budget.used[project] += weight
	return sync.OnceFunc(func() {
		budget.mu.Lock()
		defer budget.mu.Unlock()
		budget.used[project] -= weight
		if budget.used[project] == 0 {
			delete(budget.used, project)
		}
		close(budget.changed)
		budget.changed = make(chan struct{})
	}), true
}

// Acquire is TryAcquire, but waits until ctx ends for the project to release enough of its share. A
// weight above Limit fails at once.
//
// Waiting is not first come, first served: a small weight may pass a large one that does not fit yet.
// Serving in order would hold up a whole project each time a large request waits for it to drain, so
// callers should ask for amounts well below Limit.
func (budget *Projects) Acquire(ctx context.Context, project string, weight int64) (release func(), err error) {
	if weight > budget.Limit(project) {
		return nil, errExceedsCapacity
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
