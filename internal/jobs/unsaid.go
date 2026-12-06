package jobs

// A job written to the queue (new, or put back for a retry) can be claimed
// by a worker the moment the write commits, before the goroutine that wrote
// it has published its "queued" event. The unsaid marks keep the events in
// order: the worker waits to say "running" until "queued" is out.

import (
	"context"
	"time"
)

// unsay marks a job's "queued" as still to come. It is called before the
// write that lets a worker claim the job (a new job's insert, a retry's
// re-queue), and the same goroutine always calls said once the event is
// out or the write failed: nothing it waits on in between but Publish.
func (q *Queue) unsay(id int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, ok := q.unsaid[id]; !ok {
		q.unsaid[id] = make(chan struct{})
	}
}

// said marks a job's "queued" as gone out (or never to: its write
// failed), letting a worker that claimed it say "running".
func (q *Queue) said(id int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if ch, ok := q.unsaid[id]; ok {
		close(ch)
		delete(q.unsaid, id)
	}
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
