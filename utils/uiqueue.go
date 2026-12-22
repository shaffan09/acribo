package utils

import "sync"

// UIQueue runs functions on the UI goroutine. Results of background work are posted to
// it, so the state of the widgets does not need to be guarded by locks.
type UIQueue struct {
	mu    sync.Mutex
	funcs []func()
	// Invalidate requests a new frame. It must be set before the queue is used.
	Invalidate func()
}

// Post schedules f for the next frame. It can be called from any goroutine.
func (q *UIQueue) Post(f func()) {
	q.mu.Lock()
	q.funcs = append(q.funcs, f)
	q.mu.Unlock()

	if q.Invalidate != nil {
		q.Invalidate()
	}
}

// Run executes the scheduled functions. It must be called from the UI goroutine.
func (q *UIQueue) Run() {
	q.mu.Lock()
	funcs := q.funcs
	q.funcs = nil
	q.mu.Unlock()

	for _, f := range funcs {
		f()
	}
}
