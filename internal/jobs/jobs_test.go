package jobs

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

func newQueue(t *testing.T, d *db.DB) (*Queue, *events.Bus) {
	t.Helper()
	bus := events.New(time.Now)
	q := New(d, bus, clock.Real{}, slog.New(slog.NewTextHandler(io.Discard, nil)), map[string]int{"system": 2})
	q.Backoff = func(int64) time.Duration { return 0 }
	q.Idle = 20 * time.Millisecond
	return q, bus
}

func start(t *testing.T, q *Queue) context.CancelFunc {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	if err := q.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); q.Wait() })
	return cancel
}

func waitFor(t *testing.T, q *Queue, id int64, status string) View {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		v, err := q.Get(context.Background(), id)
		if err == nil && v.Status == status {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
	v, _ := q.Get(context.Background(), id)
	t.Fatalf("job %d: status %q, want %q (message %q)", id, v.Status, status, v.Message)
	return v
}

func TestRunReportsProgressOverEvents(t *testing.T) {
	q, bus := newQueue(t, dbtest.Open(t))
	q.Register(Kind{Name: "demo", Label: "Demo", Pool: "system", Handler: func(ctx context.Context, r *Run) error {
		for i := 1; i <= 4; i++ {
			r.Progress(ctx, float64(i)/4, "step")
			time.Sleep(120 * time.Millisecond)
		}
		return nil
	}})
	sub := bus.Subscribe(64, func(e events.Event) bool { return e.Type == events.JobProgress })
	start(t, q)

	v, created, err := q.Enqueue(context.Background(), "demo", nil, EnqueueOptions{})
	if err != nil || !created {
		t.Fatalf("enqueue: %v %v", created, err)
	}
	done := waitFor(t, q, v.ID, StatusDone)
	if done.Progress != 1 || done.Label != "Demo" {
		t.Fatalf("done = %+v", done)
	}

	var statuses []string
	var sawPartial bool
	timeout := time.After(time.Second)
	for len(statuses) == 0 || statuses[len(statuses)-1] != StatusDone {
		select {
		case e := <-sub.C:
			jv := e.Data.(View)
			statuses = append(statuses, jv.Status)
			if jv.Status == StatusRunning && jv.Progress > 0 && jv.Progress < 1 {
				sawPartial = true
			}
		case <-timeout:
			t.Fatalf("events = %v", statuses)
		}
	}
	if statuses[0] != StatusQueued || !sawPartial {
		t.Fatalf("events = %v partial=%v", statuses, sawPartial)
	}
}

func TestDuplicateGuard(t *testing.T) {
	q, _ := newQueue(t, dbtest.Open(t))
	q.Register(Kind{Name: "scan", Pool: "system", Handler: func(context.Context, *Run) error { return nil }})
	ctx := context.Background()
	a, created1, _ := q.Enqueue(ctx, "scan", map[string]int{"folder": 1}, EnqueueOptions{})
	b, created2, _ := q.Enqueue(ctx, "scan", map[string]int{"folder": 1}, EnqueueOptions{})
	c, created3, _ := q.Enqueue(ctx, "scan", map[string]int{"folder": 2}, EnqueueOptions{})
	if !created1 || created2 || !created3 || a.ID != b.ID || a.ID == c.ID {
		t.Fatalf("a=%d(%v) b=%d(%v) c=%d(%v)", a.ID, created1, b.ID, created2, c.ID, created3)
	}
	if _, _, err := q.Enqueue(ctx, "nope", nil, EnqueueOptions{}); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("unknown kind err = %v", err)
	}
}

func TestRetryThenFail(t *testing.T) {
	q, _ := newQueue(t, dbtest.Open(t))
	var calls atomic.Int32
	q.Register(Kind{Name: "flaky", Pool: "system", Handler: func(context.Context, *Run) error {
		if calls.Add(1) < 3 {
			return errors.New("indexer timed out")
		}
		return nil
	}})
	q.Register(Kind{Name: "broken", Pool: "system", Handler: func(context.Context, *Run) error {
		return errors.New("always broken")
	}})
	q.Register(Kind{Name: "fatal", Pool: "system", Handler: func(context.Context, *Run) error {
		return Permanent(errors.New("no such film"))
	}})
	q.Register(Kind{Name: "panics", Pool: "system", Handler: func(context.Context, *Run) error {
		panic("boom")
	}})
	start(t, q)
	ctx := context.Background()

	f, _, _ := q.Enqueue(ctx, "flaky", nil, EnqueueOptions{})
	if v := waitFor(t, q, f.ID, StatusDone); v.Attempts != 3 {
		t.Fatalf("flaky attempts = %d", v.Attempts)
	}
	b, _, _ := q.Enqueue(ctx, "broken", nil, EnqueueOptions{})
	if v := waitFor(t, q, b.ID, StatusFailed); v.Attempts != MaxAttempts {
		t.Fatalf("broken attempts = %d", v.Attempts)
	}
	p, _, _ := q.Enqueue(ctx, "fatal", nil, EnqueueOptions{})
	if v := waitFor(t, q, p.ID, StatusFailed); v.Attempts != 1 {
		t.Fatalf("permanent attempts = %d", v.Attempts)
	}
	x, _, _ := q.Enqueue(ctx, "panics", nil, EnqueueOptions{})
	if v := waitFor(t, q, x.ID, StatusFailed); v.Attempts != 1 {
		t.Fatalf("panic attempts = %d (%s)", v.Attempts, v.Message)
	}
}

func TestCancel(t *testing.T) {
	q, _ := newQueue(t, dbtest.Open(t))
	started := make(chan struct{})
	q.Register(Kind{Name: "long", Pool: "system", Handler: func(ctx context.Context, r *Run) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}})
	q.Register(Kind{Name: "later", Pool: "system", Handler: func(context.Context, *Run) error { return nil }})
	start(t, q)
	ctx := context.Background()

	l, _, _ := q.Enqueue(ctx, "long", nil, EnqueueOptions{})
	<-started
	if err := q.Cancel(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, q, l.ID, StatusCancelled)

	later, _, _ := q.Enqueue(ctx, "later", nil, EnqueueOptions{RunAfter: time.Now().Add(time.Hour)})
	if err := q.Cancel(ctx, later.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, q, later.ID, StatusCancelled)
	if err := q.Cancel(ctx, later.ID); !errors.Is(err, ErrNotCancellable) {
		t.Fatalf("second cancel err = %v", err)
	}
}

func TestRestartRequeuesRunningJobs(t *testing.T) {
	d := dbtest.Open(t)
	ctx := context.Background()

	// First process: the job starts, then the process stops mid-run.
	q1, _ := newQueue(t, d)
	started := make(chan struct{})
	var runs atomic.Int32
	handler := func(ctx context.Context, r *Run) error {
		if runs.Add(1) == 1 {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		}
		return nil
	}
	q1.Register(Kind{Name: "import", Pool: "system", Handler: handler})
	ctx1, stop1 := context.WithCancel(ctx)
	if err := q1.Start(ctx1); err != nil {
		t.Fatal(err)
	}
	v, _, _ := q1.Enqueue(ctx, "import", nil, EnqueueOptions{})
	<-started
	stop1()
	q1.Wait()
	if j, _ := d.Q.GetJob(ctx, v.ID); j.Status != StatusRunning {
		t.Fatalf("after shutdown status = %q, want running", j.Status)
	}

	// Second process: the interrupted job is queued again and completes.
	q2, _ := newQueue(t, d)
	q2.Register(Kind{Name: "import", Pool: "system", Handler: handler})
	start(t, q2)
	done := waitFor(t, q2, v.ID, StatusDone)
	if done.Attempts != 2 {
		t.Fatalf("attempts = %d", done.Attempts)
	}
}

func TestDedupeIndexBlocksRawDuplicates(t *testing.T) {
	d := dbtest.Open(t)
	ctx := context.Background()
	p := dbgen.InsertJobParams{Kind: "x", ArgsJson: "{}", Trigger: "manual", Now: 1}
	if _, err := d.Q.InsertJob(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Q.InsertJob(ctx, p); err == nil {
		t.Fatal("unique index allowed a duplicate active job")
	}
}

// TestThrottledProgressIsWrittenLater (CI, F28's push): a progress report the
// throttle holds back still reaches the database. "Read file details" reports
// after each file and then waits twenty seconds of the clock for the next one;
// when two reports came within the throttle's window, the second, the latest
// count, was dropped, and System showed the older one until the next file.
// Here the clock stands still, so only a trailing write can save it.
func TestThrottledProgressIsWrittenLater(t *testing.T) {
	d := dbtest.Open(t)
	q, _ := newQueue(t, d)
	q.clock = clock.NewFake(time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC))
	release := make(chan struct{})
	q.Register(Kind{Name: "paced", Label: "Paced", Pool: "system", Handler: func(ctx context.Context, r *Run) error {
		r.Progress(ctx, 0.1, "Read 2 of 7 files")
		r.Progress(ctx, 0.2, "Read 3 of 7 files") // the same instant: held back by the throttle
		<-release
		r.Progress(ctx, 1, "Read 7 of 7 files")
		return nil
	}})
	start(t, q)
	v, _, err := q.Enqueue(context.Background(), "paced", nil, EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var got View
	for time.Now().Before(deadline) {
		got, _ = q.Get(context.Background(), v.ID)
		if got.Status == StatusRunning && got.Message == "Read 3 of 7 files" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got.Message != "Read 3 of 7 files" || got.Progress != 0.2 {
		close(release)
		t.Fatalf("while running: status %q, progress %v, message %q; want the latest report", got.Status, got.Progress, got.Message)
	}
	close(release)
	done := waitFor(t, q, v.ID, StatusDone)
	// A trailing write never lands on a finished job.
	time.Sleep(700 * time.Millisecond)
	if after, _ := q.Get(context.Background(), v.ID); after.Message != "Read 7 of 7 files" || after.Progress != 1 || done.Message != after.Message {
		t.Fatalf("after = %+v", after)
	}
}
