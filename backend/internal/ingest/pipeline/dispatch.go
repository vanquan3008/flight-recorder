package pipeline

import (
	"context"
	"time"
)

// scopeWriters limits total writers to this multiple of the per-project limit.
const scopeWriters = 2

// Each project can use up to workers writers. A second set of slots keeps other
// projects moving even when the first project is waiting for storage or retry.
// All pending items retain their admission reservations until settle.
type projectQueue struct {
	id      string
	active  int
	pending [][]item
}

// dispatcher gathers queued events into batches, splits them by scope, and shares the writers among
// projects. Only the goroutine that runs dispatch touches it; writers report back through done.
type dispatcher struct {
	pipeline *Pipeline
	projects map[string]*projectQueue
	ready    []*projectQueue // Projects with a pending batch and spare capacity, in turn order.
	active   int
	done     chan *projectQueue

	batch []item
	timer *time.Timer
	tick  <-chan time.Time // Set while a batch waits for more events.
}

func (pipeline *Pipeline) dispatch(ctx context.Context) {
	limit := scopeWriters * pipeline.workers
	state := &dispatcher{pipeline: pipeline, projects: make(map[string]*projectQueue), done: make(chan *projectQueue, limit)}
	queue := pipeline.queue
	for queue != nil || state.active > 0 || len(state.ready) > 0 {
		for state.active < limit && len(state.ready) > 0 {
			state.startNext(ctx)
		}
		select {
		case <-ctx.Done():
			state.abort(asUnavailable(ctx, ctx.Err()))
			return
		case project := <-state.done:
			state.finish(project)
		case queued, open := <-queue:
			if !open {
				queue = nil
				state.flush()
				continue
			}
			state.add(queued, len(queue))
		case <-state.tick:
			state.flush()
		}
	}
}

// add puts an event in the current batch, which is flushed when it is full or its interval ends.
func (state *dispatcher) add(queued item, waiting int) {
	if len(state.batch) == 0 {
		state.timer = time.NewTimer(state.pipeline.flushInterval)
		state.tick = state.timer.C
		state.batch = make([]item, 0, min(state.pipeline.batchSize, waiting+1))
	}
	state.batch = append(state.batch, queued)
	if len(state.batch) >= state.pipeline.batchSize {
		state.flush()
	}
}

func (state *dispatcher) flush() {
	if len(state.batch) == 0 {
		return
	}
	state.timer.Stop()
	state.tick = nil
	for _, items := range splitScopes(state.batch) {
		state.enqueue(items)
	}
	state.batch = nil
}

func (state *dispatcher) enqueue(items []item) {
	id := items[0].event.ProjectID
	project := state.projects[id]
	if project == nil {
		project = &projectQueue{id: id}
		state.projects[id] = project
	}
	if len(project.pending) == 0 && project.active < state.pipeline.workers {
		state.ready = append(state.ready, project)
	}
	project.pending = append(project.pending, items)
}

// startNext writes one batch of the project whose turn it is. Turns go round-robin among projects with
// spare capacity. A saturated project rejoins the end of the list when one of its writes finishes.
func (state *dispatcher) startNext(ctx context.Context) {
	pipeline, project := state.pipeline, state.ready[0]
	state.ready[0] = nil
	state.ready = state.ready[1:]
	items := project.pending[0]
	project.pending[0] = nil
	project.pending = project.pending[1:]
	project.active++
	state.active++
	if len(project.pending) > 0 && project.active < pipeline.workers {
		state.ready = append(state.ready, project)
	}
	pipeline.waiting.Add(-int64(len(items)))
	pipeline.metrics.AddIngestionQueueDepth(-len(items))
	go func() {
		pipeline.persistScope(ctx, items)
		state.done <- project
	}()
}

func (state *dispatcher) finish(project *projectQueue) {
	state.active--
	if project.active == state.pipeline.workers && len(project.pending) > 0 {
		state.ready = append(state.ready, project)
	}
	project.active--
	if project.active == 0 && len(project.pending) == 0 {
		delete(state.projects, project.id)
	}
}

// abort fails every waiting request, then waits for the running writers. Shutdown closes admission and
// the input channel before cancelling writers, so requests hear back even if an active store is slow to
// exit.
func (state *dispatcher) abort(cause error) {
	pipeline := state.pipeline
	if state.timer != nil {
		state.timer.Stop()
	}
	for _, queued := range state.batch {
		pipeline.settle(queued, cause)
	}
	for _, project := range state.projects {
		for _, items := range project.pending {
			for _, queued := range items {
				pipeline.settle(queued, cause)
			}
		}
	}
	for queued := range pipeline.queue {
		pipeline.settle(queued, cause)
	}
	pipeline.metrics.AddIngestionQueueDepth(-int(pipeline.waiting.Swap(0)))
	for range state.active {
		<-state.done
	}
}

// splitScopes groups a batch by project and environment, keeping the order within each group. It sizes
// each group once: growing slices repeatedly copies large event structs and retains spare capacity until
// the last write completes.
func splitScopes(batch []item) [][]item {
	if singleScope(batch) {
		return [][]item{batch}
	}
	scopeOf := func(queued *item) [2]string { return [2]string{queued.event.ProjectID, queued.event.EnvironmentID} }
	counts := make(map[[2]string]int)
	for i := range batch {
		counts[scopeOf(&batch[i])]++
	}
	groups, positions := make([][]item, 0, len(counts)), make(map[[2]string]int, len(counts))
	for i := range batch {
		scope := scopeOf(&batch[i])
		position, found := positions[scope]
		if !found {
			position = len(groups)
			positions[scope] = position
			groups = append(groups, make([]item, 0, counts[scope]))
		}
		groups[position] = append(groups[position], batch[i])
	}
	return groups
}

func singleScope(batch []item) bool {
	first := &batch[0].event
	for i := 1; i < len(batch); i++ {
		event := &batch[i].event
		if event.ProjectID != first.ProjectID || event.EnvironmentID != first.EnvironmentID {
			return false
		}
	}
	return true
}
