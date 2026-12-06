package jobs

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

func jobEvents(e events.Event) bool { return e.Type == events.JobProgress }

// statusesUntil reads a job's events until one has the given status.
func statusesUntil(t *testing.T, sub *events.Subscription, id int64, last string) []string {
	t.Helper()
	var out []string
	for len(out) == 0 || out[len(out)-1] != last {
		select {
		case e := <-sub.C:
			if v := e.Data.(View); v.ID == id {
				out = append(out, v.Status)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("events = %v, still waiting for %s", out, last)
		}
	}
	return out
}

// A worker may claim a new job the moment it is written and say "running".
// The job's "queued" must go out before that, or the pages showed a started
// job as waiting (TestRunReportsProgressOverEvents saw [running running
// queued …] on a busy runner). Here a worker claims the job between its
// write and its "queued", every time: Enqueue holds on until the worker has
// said "running" (as it did before) or is waiting to (as it does now).
func TestQueuedIsSaidBeforeAWorkerCanSayRunning(t *testing.T) {
	q, bus := newQueue(t, dbtest.Open(t))
	release := make(chan struct{})
	q.Register(Kind{Name: "demo", Pool: "system", Handler: func(context.Context, *Run) error {
		<-release
		return nil
	}})
	all := bus.Subscribe(64, jobEvents)
	running := bus.Subscribe(64, func(e events.Event) bool {
		return jobEvents(e) && e.Data.(View).Status == StatusRunning
	})
	waiting := make(chan struct{})
	q.waiting = func(int64) { close(waiting) }
	q.afterCommit = func(int64) {
		select {
		case <-running.C:
		case <-waiting:
		case <-time.After(10 * time.Second):
			t.Error("no worker claimed the new job")
		}
	}
	start(t, q)

	v, created, err := q.Enqueue(context.Background(), "demo", nil, EnqueueOptions{})
	if err != nil || !created {
		t.Fatalf("enqueue: %v %v", created, err)
	}
	close(release)
	statuses := statusesUntil(t, all, v.ID, StatusDone)
	if len(statuses) < 2 || statuses[0] != StatusQueued || statuses[1] != StatusRunning {
		t.Fatalf("events = %v, want queued, then running", statuses)
	}
}

// The same for a retry: with no backoff, the other worker claims the job
// the moment the failed run has put it back, before that run's "queued"
// goes out, every time.
func TestARetryIsSaidQueuedBeforeItRunsAgain(t *testing.T) {
	q, bus := newQueue(t, dbtest.Open(t)) // Backoff 0, two workers
	var tries atomic.Int32
	q.Register(Kind{Name: "flaky", Pool: "system", Handler: func(context.Context, *Run) error {
		if tries.Add(1) == 1 {
			return errors.New("the first try fails")
		}
		return nil
	}})
	all := bus.Subscribe(64, jobEvents)
	second := bus.Subscribe(64, func(e events.Event) bool {
		v, ok := e.Data.(View)
		return jobEvents(e) && ok && v.Status == StatusRunning && v.Attempts == 2
	})
	again := make(chan struct{})
	q.waiting = func(id int64) {
		if j, err := q.db.Q.GetJob(context.Background(), id); err == nil && j.Attempts == 2 {
			close(again)
		}
	}
	var commits atomic.Int32
	q.afterCommit = func(int64) {
		if commits.Add(1) == 1 {
			return // the new job's; this test is about the retry
		}
		select {
		case <-second.C:
		case <-again:
		case <-time.After(10 * time.Second):
			t.Error("no worker claimed the retry")
		}
	}
	start(t, q)

	v, _, err := q.Enqueue(context.Background(), "flaky", nil, EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	statuses := statusesUntil(t, all, v.ID, StatusDone)
	want := []string{StatusQueued, StatusRunning, StatusQueued, StatusRunning, StatusDone}
	if len(statuses) != len(want) {
		t.Fatalf("events = %v, want %v", statuses, want)
	}
	for i := range want {
		if statuses[i] != want[i] {
			t.Fatalf("events = %v, want %v", statuses, want)
		}
	}
}

// Cancelled while a worker that claimed it waits for its "queued": the
// worker isn't stranded, and the job ends cancelled.
func TestAJobCancelledWhileItsQueuedIsUnsaidStillEnds(t *testing.T) {
	q, bus := newQueue(t, dbtest.Open(t))
	q.Register(Kind{Name: "slow", Pool: "system", Handler: func(ctx context.Context, _ *Run) error {
		<-ctx.Done()
		return ctx.Err()
	}})
	all := bus.Subscribe(64, jobEvents)
	waiting := make(chan struct{})
	q.waiting = func(int64) { close(waiting) }
	q.afterCommit = func(id int64) {
		select {
		case <-waiting:
		case <-time.After(10 * time.Second):
			t.Error("no worker claimed the new job")
		}
		if err := q.Cancel(context.Background(), id); err != nil {
			t.Error(err)
		}
	}
	start(t, q)

	v, _, err := q.Enqueue(context.Background(), "slow", nil, EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	statuses := statusesUntil(t, all, v.ID, StatusCancelled)
	if statuses[0] != StatusQueued {
		t.Fatalf("events = %v, want queued first", statuses)
	}
}

// The wait is bounded: should a "queued" never be said (a stuck subscriber
// in Publish, say), the worker goes on after unsaidWait, and at once at
// shutdown.
func TestAWorkerNeverWaitsForEverForAQueuedEvent(t *testing.T) {
	q, _ := newQueue(t, dbtest.Open(t))
	q.unsaidWait = 50 * time.Millisecond
	q.unsay(7)
	began := time.Now()
	q.afterSaid(context.Background(), 7)
	if took := time.Since(began); took < 50*time.Millisecond || took > 5*time.Second {
		t.Fatalf("waited %s, want about %s", took, q.unsaidWait)
	}
	q.unsaidWait = time.Hour
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	began = time.Now()
	q.afterSaid(ctx, 7)
	if took := time.Since(began); took > 5*time.Second {
		t.Fatalf("waited %s after shutdown", took)
	}
}
