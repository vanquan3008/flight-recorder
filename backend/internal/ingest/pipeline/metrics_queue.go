package pipeline

import "sync"

type metricProject struct {
	id      string
	active  int
	pending []metricBatch
}

// Keep one ready entry per eligible project. Never park a worker waiting
// for an individual project's writes to finish.
type metricQueue struct {
	changed                    *sync.Cond
	projects                   map[string]*metricProject
	ready                      []*metricProject
	size, capacity, perProject int
	closed                     bool
}

func newMetricQueue(capacity, workers int) *metricQueue {
	return &metricQueue{
		changed:    sync.NewCond(&sync.Mutex{}),
		projects:   make(map[string]*metricProject),
		capacity:   capacity,
		perProject: (workers + 1) / 2,
	}
}

func (q *metricQueue) schedule(p *metricProject) {
	q.ready = append(q.ready, p)
	q.changed.Signal()
}

func (q *metricQueue) push(batch metricBatch) bool {
	q.changed.L.Lock()
	defer q.changed.L.Unlock()
	if q.closed || q.size >= q.capacity {
		return false
	}
	id := batch.points[0].ProjectID
	p := q.projects[id]
	if p == nil {
		p = &metricProject{id: id}
		q.projects[id] = p
	}
	if len(p.pending) == 0 && p.active < q.perProject {
		q.schedule(p)
	}
	p.pending = append(p.pending, batch)
	q.size++
	return true
}

func (q *metricQueue) take(limit int) (*metricProject, []metricBatch) {
	q.changed.L.Lock()
	defer q.changed.L.Unlock()
	for len(q.ready) == 0 {
		if q.closed {
			// Any remaining work belongs to a project with active workers.
			return nil, nil
		}
		q.changed.Wait()
	}
	p := q.ready[0]
	q.ready[0] = nil
	q.ready = q.ready[1:]
	n, points := 0, 0
	for n < len(p.pending) && points+len(p.pending[n].points) <= limit {
		points += len(p.pending[n].points)
		n++
	}
	batches := p.pending[:n:n]
	p.pending = p.pending[n:]
	q.size -= n
	p.active++
	if len(p.pending) > 0 && p.active < q.perProject {
		q.schedule(p)
	}
	return p, batches
}

func (q *metricQueue) finish(p *metricProject) {
	q.changed.L.Lock()
	defer q.changed.L.Unlock()
	if p.active == q.perProject && len(p.pending) > 0 {
		q.schedule(p)
	}
	p.active--
	if p.active == 0 && len(p.pending) == 0 {
		delete(q.projects, p.id)
	}
}

func (q *metricQueue) close() {
	q.changed.L.Lock()
	defer q.changed.L.Unlock()
	q.closed = true
	q.changed.Broadcast()
}
