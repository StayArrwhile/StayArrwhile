package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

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
	all := bus.Subscribe(64, func(e events.Event) bool { return e.Type == events.JobProgress })
	running := bus.Subscribe(64, func(e events.Event) bool {
		return e.Type == events.JobProgress && e.Data.(View).Status == StatusRunning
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
	waitFor(t, q, v.ID, StatusDone)

	var statuses []string
	for len(statuses) == 0 || statuses[len(statuses)-1] != StatusDone {
		select {
		case e := <-all.C:
			statuses = append(statuses, e.Data.(View).Status)
		case <-time.After(10 * time.Second):
			t.Fatalf("events = %v", statuses)
		}
	}
	if len(statuses) < 2 || statuses[0] != StatusQueued || statuses[1] != StatusRunning {
		t.Fatalf("events = %v, want queued, then running", statuses)
	}
}
