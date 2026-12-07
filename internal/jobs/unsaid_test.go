package jobs

import (
	"context"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
)

// Enqueue cleared a new job's mark twice: once its "queued" was out, and
// again (deferred) as it returned. In between, the job could run, fail and
// be put back for a retry with a mark of its own for the same id, and the
// late clear took that mark: the worker that claimed the retry didn't
// wait, and its "running" went out before the retry's "queued" (main's
// push run 47774162548: [queued running running queued done]). A mark is
// now cleared once, by whoever made it, and clearing it late leaves a
// newer mark for the same job alone.
func TestALateSaidLeavesANewerMarkAlone(t *testing.T) {
	q, _ := newQueue(t, dbtest.Open(t))
	first := q.unsay(9) // the new job's mark, cleared as Enqueue returns
	retry := q.unsay(9) // meanwhile it ran, failed and was put back
	q.said(9, first)    // Enqueue returns

	select {
	case <-first:
	default:
		t.Fatal("clearing a mark didn't let go of the workers waiting on it")
	}
	select {
	case <-retry:
		t.Fatal("clearing the new job's mark let go of the retry's")
	default:
	}
	// A worker that claims the retry now waits for its "queued".
	waited := make(chan struct{})
	q.waiting = func(int64) { close(waited) }
	returned := make(chan struct{})
	go func() {
		q.afterSaid(context.Background(), 9)
		close(returned)
	}()
	select {
	case <-waited:
	case <-returned:
		t.Fatal("the worker that claimed the retry didn't wait for its queued")
	}
	q.said(9, retry)
	<-returned
	q.mu.Lock()
	left := len(q.unsaid)
	q.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d marks left once both were cleared", left)
	}
}
