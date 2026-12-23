package main

import "sync"

// queue passes functions from any goroutine to the one that runs them, in
// order. Adding never blocks, so that goroutine may add to its own queue.
type queue struct {
	mu    sync.Mutex
	jobs  []func()
	ready chan struct{} // has a value while there may be jobs
}

func newQueue() *queue { return &queue{ready: make(chan struct{}, 1)} }

func (q *queue) add(job func()) {
	q.mu.Lock()
	q.jobs = append(q.jobs, job)
	q.mu.Unlock()
	select {
	case q.ready <- struct{}{}:
	default:
	}
}

// run runs what has been added.
func (q *queue) run() {
	for {
		q.mu.Lock()
		jobs := q.jobs
		q.jobs = nil
		q.mu.Unlock()
		if len(jobs) == 0 {
			return
		}
		for _, job := range jobs {
			job()
		}
	}
}
