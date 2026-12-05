package app

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// fakeQueue is the job queue as the rescorer sees it: a job per args that
// is queued, running or gone, joined while it is queued or running.
type fakeQueue struct {
	mu     sync.Mutex
	status map[any]string
	asked  []any
}

func (q *fakeQueue) enqueue(_ context.Context, args any) (jobs.View, bool, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.asked = append(q.asked, args)
	if st := q.status[args]; st == jobs.StatusQueued || st == jobs.StatusRunning {
		return jobs.View{Status: st}, false, nil
	}
	q.status[args] = jobs.StatusQueued
	return jobs.View{Status: jobs.StatusQueued}, true, nil
}

func newRescorer() (*rescorer, *fakeQueue) {
	q := &fakeQueue{status: map[any]string{}}
	return &rescorer{enqueue: q.enqueue}, q
}

// A change saved while a pass runs is scored (item 159 A-2): the pass read
// the profile at its first file, and the queue joined the change to the
// running job, so the files kept the old score and drove upgrade grabs.
// The run passes again with the change.
func TestAChangeDuringARescoreIsScored(t *testing.T) {
	s, q := newRescorer()
	ctx := context.Background()
	inPass, release := make(chan struct{}), make(chan struct{})
	passes := 0
	done := make(chan error, 1)
	go func() {
		_, err := s.run(ctx, func(context.Context) (int, error) {
			passes++
			if passes == 1 {
				close(inPass)
				<-release
			}
			return 1, nil
		})
		done <- err
	}()
	<-inPass
	q.status[nil] = jobs.StatusRunning // the job the pass is in
	if err := s.changed(ctx); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if passes != 2 {
		t.Errorf("%d passes, want 2: the change saved during the first was never scored", passes)
	}
	if len(q.asked) != 0 {
		t.Errorf("queued %v beside a run that passes again anyway", q.asked)
	}
}

// A change that comes once the run's last pass has ended, while its job is
// still finishing (its result not yet written), gets a job of its own: the
// queue would join it to the finishing one, which never looks again.
func TestAChangeWhileARescoreFinishesQueuesAnother(t *testing.T) {
	s, q := newRescorer()
	ctx := context.Background()
	if _, err := s.run(ctx, func(context.Context) (int, error) { return 0, nil }); err != nil {
		t.Fatal(err)
	}
	q.status[nil] = jobs.StatusRunning // finishing
	if err := s.changed(ctx); err != nil {
		t.Fatal(err)
	}
	if len(q.asked) != 2 || q.status[rescoreAgain{Again: 1}] != jobs.StatusQueued {
		t.Errorf("asked the queue for %v (%v), want a second job beside the finishing one", q.asked, q.status)
	}
	// Both names finishing at once: a third.
	s2, q2 := newRescorer()
	q2.status[nil], q2.status[rescoreAgain{Again: 1}] = jobs.StatusRunning, jobs.StatusRunning
	if err := s2.changed(ctx); err != nil {
		t.Fatal(err)
	}
	if q2.status[rescoreAgain{Again: 2}] != jobs.StatusQueued {
		t.Errorf("asked the queue for %v (%v), want a third job", q2.asked, q2.status)
	}
}

// With no run going, a change queues one job, and a second change joins it
// while it waits: it reads every profile when it starts.
func TestAChangeQueuesOneRescore(t *testing.T) {
	s, q := newRescorer()
	ctx := context.Background()
	for range 2 {
		if err := s.changed(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(q.asked) != 2 || q.asked[0] != nil || q.asked[1] != nil || len(q.status) != 1 {
		t.Errorf("asked the queue for %v (%v), want one job, joined", q.asked, q.status)
	}
}

// A run that fails stops looking at changes, so the next change queues a
// job again rather than counting on it.
func TestAFailedRescoreLeavesChangesToTheQueue(t *testing.T) {
	s, q := newRescorer()
	ctx := context.Background()
	boom := errors.New("disk gone")
	if _, err := s.run(ctx, func(context.Context) (int, error) { return 0, boom }); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if err := s.changed(ctx); err != nil {
		t.Fatal(err)
	}
	if len(q.asked) != 1 {
		t.Errorf("asked the queue for %v, want a job", q.asked)
	}
}
