package jobs

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
)

// Item 159 A-2's class: a job that re-evaluates what has changed (the
// files' scores, the storm warnings) joined a request to the run already
// under way, and lost it when that run had already read the state. A Rerun
// job asked for while it runs runs again before it finishes; asked for in
// its finishing window, past its last look, a new job is queued. A job that
// isn't a Rerun one is joined, as before.
func TestAChangeWhileAJobFinishesRunsItAgain(t *testing.T) {
	q, _ := newQueue(t, dbtest.Open(t))
	var runs, plainRuns atomic.Int32
	entered, release := make(chan struct{}, 4), make(chan struct{})
	q.Register(Kind{Name: "eval", Label: "Eval", Pool: "system", Rerun: true, Handler: func(ctx context.Context, r *Run) error {
		if runs.Add(1) == 1 {
			entered <- struct{}{}
			<-release // the first run holds until the test has asked again
		}
		return nil
	}})
	q.Register(Kind{Name: "plain", Label: "Plain", Pool: "system", Handler: func(ctx context.Context, r *Run) error {
		if plainRuns.Add(1) == 1 {
			entered <- struct{}{}
			<-release
		}
		return nil
	}})
	start(t, q)
	ctx := context.Background()

	// Asked for while it runs: the same job, run again.
	a, _, err := q.Enqueue(ctx, "eval", nil, EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	b, created, err := q.Enqueue(ctx, "eval", nil, EnqueueOptions{})
	if err != nil || created || b.ID != a.ID {
		t.Fatalf("asked again while it ran: %+v created %v %v; want the same job", b, created, err)
	}
	// Asked for in its finishing window: once the job has ended, a job of
	// its own (the jobs table holds one active job per kind and args).
	met := make(chan struct{})
	late := make(chan View, 1)
	var once atomic.Bool
	metFinishing = func(id int64) {
		if id == a.ID {
			close(met)
		}
	}
	beforeFinish = func(id int64) {
		if id != a.ID || !once.CompareAndSwap(false, true) {
			return
		}
		go func() {
			v, created, err := q.Enqueue(ctx, "eval", nil, EnqueueOptions{})
			if err != nil || !created || v.ID == a.ID {
				t.Errorf("asked for while finishing: %+v created %v %v; want a new job", v, created, err)
			}
			late <- v
		}()
		<-met // the request met the finishing window before the job ended
	}
	t.Cleanup(func() { beforeFinish, metFinishing = nil, nil })
	release <- struct{}{}
	waitFor(t, q, a.ID, StatusDone)
	v := <-late
	waitFor(t, q, v.ID, StatusDone)
	if n := runs.Load(); n != 3 {
		t.Fatalf("the job ran %d times, want 3: the first, again for the request while it ran, and the job queued while it finished", n)
	}

	// A job that isn't a Rerun one is joined, as before.
	p, _, err := q.Enqueue(ctx, "plain", nil, EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	if v, created, err := q.Enqueue(ctx, "plain", nil, EnqueueOptions{}); err != nil || created || v.ID != p.ID {
		t.Fatalf("a plain job asked again: %+v created %v %v", v, created, err)
	}
	release <- struct{}{}
	waitFor(t, q, p.ID, StatusDone)
	if n := plainRuns.Load(); n != 1 {
		t.Fatalf("a plain job ran %d times, want 1", n)
	}
}
