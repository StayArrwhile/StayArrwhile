package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestCancelAJobThatJustStarted (v0.2.3, hardening J1): a worker claims a
// job (status running) a moment before it lists the job as running. Cancel
// in that gap found the job neither queued nor running, answered "already
// finished", and the job ran to the end.
func TestCancelAJobThatJustStarted(t *testing.T) {
	ctx := context.Background()
	q, _ := newQueue(t, dbtest.Open(t))
	ran := false
	q.Register(Kind{Name: "long", Pool: "system", Handler: func(ctx context.Context, _ *Run) error {
		// A real handler works until it is done or told to stop.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		ran = true
		return nil
	}})
	v, _, err := q.Enqueue(ctx, "long", nil, EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// The worker's first step: the claim. Its second (execute) comes after
	// the Cancel below.
	job, err := q.db.Q.ClaimJob(ctx, dbgen.ClaimJobParams{Now: q.clock.Now().UnixMilli(), Kinds: []string{"long"}})
	if err != nil || job.ID != v.ID {
		t.Fatalf("claim: %+v %v", job, err)
	}
	if err := q.Cancel(ctx, v.ID); err != nil {
		t.Fatalf("cancel a job that had just been claimed: %v", err)
	}
	q.execute(ctx, job)
	got, err := q.Get(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusCancelled || ran {
		t.Errorf("status = %s, handler ran = %v; want cancelled and not run", got.Status, ran)
	}
	// A job that really has finished still can't be cancelled.
	if err := q.Cancel(ctx, v.ID); err != ErrNotCancellable {
		t.Errorf("cancel a finished job: %v, want ErrNotCancellable", err)
	}
	if len(q.cancelling) != 0 {
		t.Errorf("%d pending cancels left behind", len(q.cancelling))
	}
}

// TestFinishOnlyARunningJob (v0.2.3, hardening J2): a worker's result is
// written only while the job is still running, so it can't write over a
// status something else set.
func TestFinishOnlyARunningJob(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	q, _ := newQueue(t, d)
	q.Register(Kind{Name: "quick", Pool: "system", Handler: func(context.Context, *Run) error {
		// While the handler runs, the row is settled by someone else.
		_, err := d.SQL.Exec("UPDATE jobs SET status = 'cancelled', message = 'Cancelled elsewhere'")
		return err
	}})
	v, _, err := q.Enqueue(ctx, "quick", nil, EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	job, err := q.db.Q.ClaimJob(ctx, dbgen.ClaimJobParams{Now: q.clock.Now().UnixMilli(), Kinds: []string{"quick"}})
	if err != nil {
		t.Fatal(err)
	}
	q.execute(ctx, job)
	if got, _ := q.Get(ctx, v.ID); got.Status != StatusCancelled || got.Message != "Cancelled elsewhere" {
		t.Errorf("job = %s %q, want the other writer's cancelled kept", got.Status, got.Message)
	}
}

// TestJobResultSurvivesABusyDatabase (v0.2.3, hardening J3; found by the
// timed CI run): when a job finished while another writer held the
// database past the 5 s busy timeout, its result couldn't be saved, the
// worker gave up, and the job stayed "running" for good. The duplicate
// guard then refused to queue that job again until a restart: a stuck
// rss_sync means no more RSS. The worker now keeps trying to record it.
func TestJobResultSurvivesABusyDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("holds the write lock past the 5 s busy timeout")
	}
	ctx := context.Background()
	d := dbtest.Open(t)
	q, _ := newQueue(t, d)
	started, locked := make(chan struct{}), make(chan struct{})
	q.Register(Kind{Name: "rss_sync", Pool: "system", Handler: func(context.Context, *Run) error {
		close(started)
		<-locked // finish only once the other writer holds the lock
		return nil
	}})
	start(t, q)
	v, _, err := q.Enqueue(ctx, "rss_sync", nil, EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	// Another writer (a long import transaction, say) takes the lock and
	// keeps it longer than the busy timeout.
	conn, err := d.SQL.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	close(locked)
	time.Sleep(6 * time.Second) // the busy timeout is 5 s: the first attempt to record the result has failed by now
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		got, err := q.Get(ctx, v.ID)
		if err == nil && got.Status == StatusDone {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the job is still %q after the database was free again: its result was never recorded", got.Status)
		}
		time.Sleep(50 * time.Millisecond)
	}
	// And it can be queued again.
	if _, created, err := q.Enqueue(ctx, "rss_sync", nil, EnqueueOptions{}); err != nil || !created {
		t.Errorf("the job couldn't be queued again: created=%v err=%v", created, err)
	}
}
