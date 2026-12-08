package jobs

// A job written to the queue (new, or put back for a retry) can be claimed
// by a worker the moment the write commits, before the goroutine that wrote
// it has published its "queued" event. The unsaid marks keep the events in
// order: the worker waits to say "running" until "queued" is out.

import (
	"context"
	"time"
)

// unsay marks a job's "queued" as still to come, and returns the mark. It
// is called before the write that lets a worker claim the job (a new job's
// insert, a retry's re-queue), and the same goroutine clears that mark with
// said, exactly once, when the event is out or the write failed: nothing
// it waits on in between but Publish. Every mark is a new one. A later
// mark for the same id (a retry; a new job that took the id of one whose
// write failed) takes its place, and clearing the earlier mark late never
// touches it: that cleared a retry's mark once, and its "running" went out
// before its "queued".
func (q *Queue) unsay(id int64) chan struct{} {
	ch := make(chan struct{})
	q.mu.Lock()
	q.unsaid[id] = ch
	q.mu.Unlock()
	return ch
}

// said clears a mark unsay made: a worker waiting on it may say "running".
// The mark leaves the map only if no newer one has taken its place.
func (q *Queue) said(id int64, ch chan struct{}) {
	q.mu.Lock()
	if q.unsaid[id] == ch {
		delete(q.unsaid, id)
	}
	q.mu.Unlock()
	close(ch)
}

// afterSaid waits until a job's "queued" has gone out, when a worker
// claimed it between that write and that event; or until shutdown, or
// unsaidWait.
func (q *Queue) afterSaid(root context.Context, id int64) {
	q.mu.Lock()
	ch := q.unsaid[id]
	q.mu.Unlock()
	if ch == nil {
		return
	}
	if q.waiting != nil {
		q.waiting(id)
	}
	t := time.NewTimer(q.unsaidWait)
	defer t.Stop()
	select {
	case <-ch:
	case <-root.Done():
	case <-t.C:
		q.log.Warn("a job's queued event hadn't gone out; it starts anyway", "job", id, "waited", q.unsaidWait)
	}
}
