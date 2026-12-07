// Package jobs is the single, database-backed job queue.
//
// Anything that takes longer than a request becomes a job. Jobs belong to a
// kind; kinds belong to a worker pool with a concurrency limit. Jobs report
// progress (published as job.progress events), are retried with exponential
// back-off up to MaxAttempts, can be cancelled, and are never queued twice
// with the same kind and arguments. On startup, jobs left "running" by a
// crash or restart are queued again.
package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

// MaxAttempts is how many times a failing job runs before it is marked failed.
const MaxAttempts = 5

// Pools and their concurrency (ARCHITECTURE §5).
var DefaultPools = map[string]int{
	"search":    3,
	"metadata":  4,
	"import":    2,
	"subtitles": 2,
	// Subtitle syncs read a whole film's audio: one at a time (item 58).
	"subsync": 1,
	"system":  2,
	"migrate": 1, // one import scan or run at a time
	// The storm-warning evaluation (v0.2.4): a few milliseconds of reading
	// the database, which the Forecast waits on. In "metadata" it queued
	// behind minutes of rate-limited MusicBrainz refreshes.
	"forecast": 1,
	// The file facts (v0.3.2): "Read file details" keeps one worker for hours
	// at a few files a minute; the other reads the files an import just placed.
	"filefacts": 2,
	// Moving titles' folders to another root folder (item 104): one at a
	// time, since a move is bound by the disks.
	"move": 1,
}

// Handler runs one job. It must honour ctx cancellation and should be
// idempotent: a job interrupted by a restart runs again from the start.
type Handler func(ctx context.Context, run *Run) error

// Kind registers a job type.
type Kind struct {
	Name    string
	Label   string // plain words for the UI, e.g. "RSS sync"
	Pool    string
	Handler Handler
	// Rerun is for a job that re-evaluates what has changed (the files'
	// scores, the storm warnings). Asked for again while it runs, it runs
	// again before it finishes; asked for once it is finishing, a new job
	// is queued. Joined to the run already under way, the request was lost
	// when that run had already read the state (item 159 A-2's class).
	Rerun bool
}

// Status values.
const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusDone      = "done"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Triggers.
const (
	TriggerManual   = "manual"
	TriggerSchedule = "schedule"
	TriggerSystem   = "system"
)

// View is the public shape of a job (API responses and SSE events).
type View struct {
	ID         int64   `json:"id"`
	Kind       string  `json:"kind"`
	Label      string  `json:"label"`
	Status     string  `json:"status"`
	Progress   float64 `json:"progress"`
	Message    string  `json:"message"`
	Trigger    string  `json:"trigger"`
	Attempts   int64   `json:"attempts"`
	CreatedAt  int64   `json:"createdAt"`
	StartedAt  int64   `json:"startedAt"`
	FinishedAt int64   `json:"finishedAt"`
}

type permanentError struct{ err error }

func (p permanentError) Error() string { return p.err.Error() }
func (p permanentError) Unwrap() error { return p.err }

// Permanent marks an error that retrying will not fix.
func Permanent(err error) error { return permanentError{err} }

// Run is passed to a handler.
type Run struct {
	Job dbgen.Job
	q   *Queue

	mu        sync.Mutex
	lastWrite time.Time
	lastPub   time.Time
	progress  float64
	message   string
	// trailing is the write of a report the throttle held back (nil when
	// none is waiting); ended stops it once the handler has returned.
	trailing *time.Timer
	ended    bool
	// flushMu keeps a trailing write and the job's end apart, so the
	// finished job's row and event always come last.
	flushMu sync.Mutex
}

// writeEvery is the least time between a run's progress writes to the
// database. A report it holds back is written when the window has passed
// (a trailing write), timed on the wall clock: the throttle spares the
// database, and a job that then waits on the queue's clock (a paced job,
// or a test's fake clock) must not leave an older message showing.
const writeEvery = 500 * time.Millisecond

// Args decodes the job's JSON arguments into dst.
func (r *Run) Args(dst any) error {
	if err := json.Unmarshal([]byte(r.Job.ArgsJson), dst); err != nil {
		return Permanent(fmt.Errorf("decode job args: %w", err))
	}
	return nil
}

// Progress reports progress (0–1) and a short message in plain words.
// Writes to the database are throttled; events are throttled less.
func (r *Run) Progress(ctx context.Context, p float64, msg string) {
	if p < 0 {
		p = 0
	}
	if p > 1 {
		p = 1
	}
	r.mu.Lock()
	r.progress, r.message = p, msg
	now := r.q.clock.Now()
	write := now.Sub(r.lastWrite) >= writeEvery || p == 1
	pub := now.Sub(r.lastPub) >= 100*time.Millisecond || p == 1
	if write {
		r.lastWrite = now
		if r.trailing != nil {
			r.trailing.Stop()
			r.trailing = nil
		}
	} else if r.trailing == nil && !r.ended {
		r.trailing = time.AfterFunc(writeEvery, r.flush)
	}
	if pub {
		r.lastPub = now
	}
	r.mu.Unlock()
	if write {
		if err := r.q.db.Q.UpdateJobProgress(ctx, dbgen.UpdateJobProgressParams{Progress: p, Message: msg, ID: r.Job.ID}); err != nil && ctx.Err() == nil {
			r.q.log.Warn("job progress not saved", "job", r.Job.ID, "kind", r.Job.Kind, "err", err)
		}
	}
	if pub {
		v := r.q.view(r.Job)
		v.Status, v.Progress, v.Message = StatusRunning, p, msg
		r.q.bus.Publish(events.JobProgress, events.Admins, v)
	}
}

// flush is the trailing write: the latest report the throttle held back,
// to the database and as an event, unless the handler has returned.
func (r *Run) flush() {
	r.flushMu.Lock()
	defer r.flushMu.Unlock()
	r.mu.Lock()
	r.trailing = nil
	if r.ended {
		r.mu.Unlock()
		return
	}
	p, msg := r.progress, r.message
	now := r.q.clock.Now()
	r.lastWrite, r.lastPub = now, now
	r.mu.Unlock()
	// Only while the job is still running (the query checks), so it never
	// lands on a finished or re-queued job.
	if err := r.q.db.Q.UpdateJobProgress(context.Background(), dbgen.UpdateJobProgressParams{Progress: p, Message: msg, ID: r.Job.ID}); err != nil {
		r.q.log.Warn("job progress not saved", "job", r.Job.ID, "kind", r.Job.Kind, "err", err)
		return
	}
	v := r.q.view(r.Job)
	v.Status, v.Progress, v.Message = StatusRunning, p, msg
	r.q.bus.Publish(events.JobProgress, events.Admins, v)
}

// end stops any trailing write; it waits for one already writing, so the
// job's result is written and published after it.
func (r *Run) end() {
	r.flushMu.Lock()
	defer r.flushMu.Unlock()
	r.mu.Lock()
	r.ended = true
	if r.trailing != nil {
		r.trailing.Stop()
		r.trailing = nil
	}
	r.mu.Unlock()
}

// Queue is the job queue.
type Queue struct {
	db    *db.DB
	bus   *events.Bus
	clock clock.Clock
	log   *slog.Logger

	kinds map[string]Kind
	pools map[string]int
	wake  map[string]chan struct{}

	mu      sync.Mutex
	running map[int64]context.CancelFunc
	// cancelling holds jobs cancelled between a worker's claim and the
	// moment it lists them as running; the worker stops them as it starts.
	cancelling map[int64]bool
	// again holds Rerun jobs asked for while they ran; finishing those past
	// their last look at again, closed once their result is written (both
	// under mu).
	again     map[int64]bool
	finishing map[int64]chan struct{}
	// unsaid holds jobs written to the queue (new, or put back for a retry)
	// whose "queued" event hasn't gone out yet, closed once it has (under
	// mu): a worker that claims one in that moment waits to say "running",
	// so a started job is never shown as queued after.
	unsaid map[int64]chan struct{}
	wg     sync.WaitGroup

	// Backoff returns the delay before attempt n+1 (n ≥ 1). Tests shorten it.
	Backoff func(attempt int64) time.Duration
	// Idle is the longest a worker sleeps before looking for work again.
	Idle time.Duration

	// unsaidWait bounds afterSaid: said always comes within moments, but a
	// worker never waits on it for ever (a stuck subscriber in Publish, say).
	unsaidWait time.Duration

	// Test seams, nil in use: afterCommit runs once a job is written to the
	// queue (new, or put back for a retry), before its "queued" goes out;
	// waiting runs when a worker waits for that "queued".
	afterCommit, waiting func(id int64)
}

// New returns a queue. Register kinds before Start.
func New(d *db.DB, bus *events.Bus, c clock.Clock, log *slog.Logger, pools map[string]int) *Queue {
	if pools == nil {
		pools = DefaultPools
	}
	q := &Queue{
		db: d, bus: bus, clock: c, log: log,
		kinds: map[string]Kind{}, pools: pools, wake: map[string]chan struct{}{},
		running:    map[int64]context.CancelFunc{},
		cancelling: map[int64]bool{},
		again:      map[int64]bool{},
		finishing:  map[int64]chan struct{}{},
		unsaid:     map[int64]chan struct{}{},
		Backoff: func(n int64) time.Duration {
			d := 30 * time.Second << (n - 1)
			if d > 30*time.Minute {
				d = 30 * time.Minute
			}
			return d
		},
		Idle:       5 * time.Second,
		unsaidWait: 5 * time.Second,
	}
	for name, n := range pools {
		q.wake[name] = make(chan struct{}, n)
	}
	return q
}

// Register adds a kind. It panics on programmer errors (unknown pool,
// duplicate name) so they surface at startup.
func (q *Queue) Register(k Kind) {
	if _, ok := q.pools[k.Pool]; !ok {
		panic(fmt.Sprintf("jobs: kind %q uses unknown pool %q", k.Name, k.Pool))
	}
	if _, dup := q.kinds[k.Name]; dup {
		panic(fmt.Sprintf("jobs: kind %q registered twice", k.Name))
	}
	q.kinds[k.Name] = k
}

// Kinds lists registered kinds sorted by name.
func (q *Queue) Kinds() []Kind {
	out := make([]Kind, 0, len(q.kinds))
	for _, k := range q.kinds {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Label returns the plain-words label of a kind.
func (q *Queue) Label(kind string) string {
	if k, ok := q.kinds[kind]; ok && k.Label != "" {
		return k.Label
	}
	return kind
}

func (q *Queue) view(j dbgen.Job) View {
	return View{
		ID: j.ID, Kind: j.Kind, Label: q.Label(j.Kind), Status: j.Status, Progress: j.Progress,
		Message: j.Message, Trigger: j.Trigger, Attempts: j.Attempts,
		CreatedAt: j.CreatedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt,
	}
}

// View converts a stored job to its public shape.
func (q *Queue) View(j dbgen.Job) View { return q.view(j) }

// EnqueueOptions tune Enqueue.
type EnqueueOptions struct {
	Priority int64
	RunAfter time.Time
	Trigger  string
	ParentID *int64
}

// ErrUnknownKind is returned when enqueuing an unregistered kind.
var ErrUnknownKind = errors.New("unknown job kind")

// Enqueue adds a job unless an identical one (same kind and args) is
// already queued or running, in which case that job is returned with
// created=false.
func (q *Queue) Enqueue(ctx context.Context, kind string, args any, o EnqueueOptions) (View, bool, error) {
	k, ok := q.kinds[kind]
	if !ok {
		return View{}, false, fmt.Errorf("%w: %s", ErrUnknownKind, kind)
	}
	if args == nil {
		args = struct{}{}
	}
	b, err := json.Marshal(args)
	if err != nil {
		return View{}, false, fmt.Errorf("encode job args: %w", err)
	}
	if o.Trigger == "" {
		o.Trigger = TriggerManual
	}
	var job dbgen.Job
	created := false
	var finishing <-chan struct{}
	var mark chan struct{}
	err = q.db.Tx(ctx, func(tx *dbgen.Queries) error {
		existing, err := tx.FindActiveJob(ctx, dbgen.FindActiveJobParams{Kind: kind, ArgsJson: string(b)})
		if err == nil {
			if k.Rerun && existing.Status == StatusRunning {
				// A Rerun job runs again for this request; past its last
				// look (finishing), the request waits for it to end and
				// gets a job of its own (item 159 A-2's class).
				if finishing = q.runAgain(existing.ID); finishing != nil {
					return errFinishing
				}
			}
			job = existing
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("check duplicate job: %w", err)
		}
		var runAfter int64
		if !o.RunAfter.IsZero() {
			runAfter = o.RunAfter.UnixMilli()
		}
		job, err = tx.InsertJob(ctx, dbgen.InsertJobParams{
			Kind: kind, ArgsJson: string(b), Priority: o.Priority, RunAfter: runAfter,
			Trigger: o.Trigger, Now: q.clock.Now().UnixMilli(), ParentID: o.ParentID,
		})
		if err != nil {
			return fmt.Errorf("insert job: %w", err)
		}
		created = true
		// Before the commit, so no worker can claim the job without seeing
		// that its "queued" is still to come.
		mark = q.unsay(job.ID)
		return nil
	})
	if created {
		// Once, as Enqueue returns: after its "queued" below, or at once if
		// the write failed.
		defer q.said(job.ID, mark)
	}
	if errors.Is(err, errFinishing) {
		select {
		case <-finishing:
			return q.Enqueue(ctx, kind, args, o) // ended: no job like it now
		case <-ctx.Done():
			return View{}, false, ctx.Err()
		}
	}
	if err != nil {
		return View{}, false, err
	}
	v := q.view(job)
	if created {
		if q.afterCommit != nil {
			q.afterCommit(job.ID)
		}
		q.bus.Publish(events.JobProgress, events.Admins, v)
		select {
		case q.wake[k.Pool] <- struct{}{}:
		default:
		}
	}
	return v, created, nil
}

// ErrNotCancellable is returned for jobs that already finished.
var ErrNotCancellable = errors.New("job already finished")

// Cancel stops a queued or running job.
func (q *Queue) Cancel(ctx context.Context, id int64) error {
	q.mu.Lock()
	cancel, running := q.running[id]
	q.mu.Unlock()
	if running {
		cancel()
		return nil
	}
	j, err := q.db.Q.CancelQueuedJob(ctx, dbgen.CancelQueuedJobParams{Now: q.clock.Now().UnixMilli(), ID: id})
	if errors.Is(err, sql.ErrNoRows) {
		// Not queued. A worker may have claimed it a moment ago and not yet
		// listed it as running: leave word, and the worker stops it as it
		// starts (v0.2.3, hardening J1).
		if cur, gerr := q.db.Q.GetJob(ctx, id); gerr == nil && cur.Status == StatusRunning {
			q.mu.Lock()
			cancel, running := q.running[id]
			if !running {
				q.cancelling[id] = true
			}
			q.mu.Unlock()
			if running {
				cancel()
				return nil
			}
			// It may have finished between the two looks: then nobody will
			// collect the word left for it.
			if cur, gerr := q.db.Q.GetJob(ctx, id); gerr != nil || cur.Status != StatusRunning {
				q.mu.Lock()
				delete(q.cancelling, id)
				q.mu.Unlock()
			}
			return nil
		}
		return ErrNotCancellable
	}
	if err != nil {
		return fmt.Errorf("cancel job: %w", err)
	}
	q.bus.Publish(events.JobProgress, events.Admins, q.view(j))
	return nil
}

// Start re-queues interrupted jobs and starts the worker pools. Workers stop
// when ctx is cancelled; call Wait to block until they have.
func (q *Queue) Start(ctx context.Context) error {
	n, err := q.db.Q.RequeueRunningJobs(ctx)
	if err != nil {
		return fmt.Errorf("requeue interrupted jobs: %w", err)
	}
	if n > 0 {
		q.log.Info("re-queued jobs interrupted by a restart", "count", n)
	}
	for pool, size := range q.pools {
		var kinds []string
		for _, k := range q.kinds {
			if k.Pool == pool {
				kinds = append(kinds, k.Name)
			}
		}
		if len(kinds) == 0 {
			continue
		}
		for i := 0; i < size; i++ {
			q.wg.Add(1)
			go q.worker(ctx, pool, kinds)
		}
	}
	return nil
}

// Wait blocks until all workers have stopped.
func (q *Queue) Wait() { q.wg.Wait() }

func (q *Queue) worker(ctx context.Context, pool string, kinds []string) {
	defer q.wg.Done()
	for {
		if ctx.Err() != nil {
			return
		}
		job, err := q.db.Q.ClaimJob(ctx, dbgen.ClaimJobParams{Now: q.clock.Now().UnixMilli(), Kinds: kinds})
		if err == nil {
			q.execute(ctx, job)
			continue
		}
		switch {
		case errors.Is(err, sql.ErrNoRows) || ctx.Err() != nil:
		case db.IsBusy(err):
			// Another writer holds the database; this worker looks again
			// in a moment anyway. Not an error.
			q.log.Debug("database busy; the worker will look for a job again", "pool", pool)
		default:
			q.log.Error("claim job failed", "pool", pool, "err", err)
		}
		wait := q.Idle
		if next, err := q.db.Q.NextRunAfter(ctx, q.clock.Now().UnixMilli()); err == nil && next > 0 {
			if d := time.UnixMilli(next).Sub(q.clock.Now()); d < wait {
				wait = max(d, 10*time.Millisecond)
			}
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-q.wake[pool]:
			t.Stop()
		case <-t.C:
		}
	}
}

func (q *Queue) execute(root context.Context, job dbgen.Job) {
	// Claimed between the write that queued it and its "queued" event: that
	// event goes first. First of all here, because the run that put a retry
	// back says it only once its own entries below are gone.
	q.afterSaid(root, job.ID)
	k := q.kinds[job.Kind]
	ctx, cancel := context.WithCancel(root)
	q.mu.Lock()
	q.running[job.ID] = cancel
	if q.cancelling[job.ID] {
		// Cancelled between the claim and now.
		delete(q.cancelling, job.ID)
		cancel()
	}
	q.mu.Unlock()
	var requeue chan struct{} // a retry's mark, once it is put back
	defer func() {
		cancel()
		q.mu.Lock()
		delete(q.running, job.ID)
		delete(q.cancelling, job.ID)
		delete(q.again, job.ID)
		if ch, ok := q.finishing[job.ID]; ok {
			close(ch) // its result is written: a request waiting on it may queue its own
			delete(q.finishing, job.ID)
		}
		q.mu.Unlock()
		if requeue != nil {
			q.said(job.ID, requeue) // its "queued" went out (or the re-queue failed)
		}
	}()

	log := q.log.With("job", job.ID, "kind", job.Kind, "attempt", job.Attempts)
	run := &Run{Job: job, q: q}
	q.bus.Publish(events.JobProgress, events.Admins, q.view(job))
	log.Debug("job started")

	err := safeRun(ctx, k.Handler, run)
	for err == nil && k.Rerun && q.takeAgain(job.ID) {
		log.Debug("job runs again: asked for while it ran")
		err = safeRun(ctx, k.Handler, run)
	}
	run.end()

	// The process is shutting down: leave the job "running" so the next
	// start re-queues it.
	if root.Err() != nil {
		log.Info("job interrupted by shutdown; it will run again after restart")
		return
	}
	// Use a fresh context: the job's own ctx may be cancelled.
	bg := context.WithoutCancel(root)
	now := q.clock.Now()
	run.mu.Lock()
	progress, message := run.progress, run.message
	run.mu.Unlock()

	// record writes the job's result.
	var record func() (dbgen.Job, error)
	switch {
	case err == nil:
		if message == "" {
			message = "Finished"
		}
		record = func() (dbgen.Job, error) {
			return q.db.Q.FinishJob(bg, dbgen.FinishJobParams{Status: StatusDone, Progress: 1, Message: message, Now: now.UnixMilli(), ID: job.ID})
		}
		log.Info("job finished", "took", now.Sub(time.UnixMilli(job.StartedAt)), "message", message)
	case ctx.Err() != nil:
		record = func() (dbgen.Job, error) {
			return q.db.Q.FinishJob(bg, dbgen.FinishJobParams{Status: StatusCancelled, Progress: progress, Message: "Cancelled", Now: now.UnixMilli(), ID: job.ID})
		}
		log.Info("job cancelled")
	default:
		var perm permanentError
		if job.Attempts < MaxAttempts && !errors.As(err, &perm) {
			delay := q.Backoff(job.Attempts)
			msg := fmt.Sprintf("Failed (attempt %d of %d): %v. Trying again at %s.", job.Attempts, MaxAttempts, err, now.Add(delay).Format("15:04"))
			record = func() (dbgen.Job, error) {
				return q.db.Q.RetryJob(bg, dbgen.RetryJobParams{RunAfter: now.Add(delay).UnixMilli(), Message: msg, ID: job.ID})
			}
			// Back in the queue once written, so a worker may claim it
			// before its "queued" below goes out (a short backoff): it
			// waits for it, as for a new job's.
			requeue = q.unsay(job.ID)
			log.Warn("job failed; will retry", "err", err, "retry_in", delay)
		} else {
			msg := fmt.Sprintf("Failed: %v", err)
			record = func() (dbgen.Job, error) {
				return q.db.Q.FinishJob(bg, dbgen.FinishJobParams{Status: StatusFailed, Progress: progress, Message: msg, Now: now.UnixMilli(), ID: job.ID})
			}
			log.Error("job failed", "err", err)
		}
	}
	// A result that can't be saved because the database is busy (another
	// writer held it past the busy timeout) is tried again until it can, or
	// until shutdown. Giving up left the job "running" for good, and the
	// duplicate guard then refused to queue that job again until a restart
	// (v0.2.3, hardening J3).
	final, dbErr := record()
	for wait := 250 * time.Millisecond; db.IsBusy(dbErr); wait = min(wait*2, 5*time.Second) {
		log.Warn("job result not recorded yet: the database is busy; trying again", "in", wait)
		select {
		case <-root.Done():
			log.Info("shutting down with the job's result unrecorded; it will run again after restart")
			return
		case <-time.After(wait):
		}
		final, dbErr = record()
	}
	if errors.Is(dbErr, sql.ErrNoRows) {
		// The result applies only to a job that is still running (v0.2.3,
		// hardening J2): something else settled this one meanwhile.
		log.Warn("job result not recorded: the job is no longer running")
		return
	}
	if dbErr != nil {
		log.Error("could not record job result", "err", dbErr)
		return
	}
	if requeue != nil && q.afterCommit != nil {
		q.afterCommit(job.ID)
	}
	q.bus.Publish(events.JobProgress, events.Admins, q.view(final))
}

func safeRun(ctx context.Context, h Handler, run *Run) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = Permanent(fmt.Errorf("job crashed: %v", r))
		}
	}()
	return h(ctx, run)
}

// Get returns one job.
func (q *Queue) Get(ctx context.Context, id int64) (View, error) {
	j, err := q.db.Q.GetJob(ctx, id)
	if err != nil {
		return View{}, err
	}
	return q.view(j), nil
}

// List returns recent jobs, newest first, optionally filtered by status.
func (q *Queue) List(ctx context.Context, status string, limit int64) ([]View, error) {
	var js []dbgen.Job
	var err error
	if status != "" {
		js, err = q.db.Q.ListJobsByStatus(ctx, dbgen.ListJobsByStatusParams{Status: status, Lim: limit})
	} else {
		js, err = q.db.Q.ListJobs(ctx, dbgen.ListJobsParams{Status: status, Lim: limit})
	}
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	out := make([]View, len(js))
	for i, j := range js {
		out[i] = q.view(j)
	}
	return out, nil
}

// Active returns queued and running jobs.
func (q *Queue) Active(ctx context.Context) ([]View, error) {
	js, err := q.db.Q.ListActiveJobs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active jobs: %w", err)
	}
	out := make([]View, len(js))
	for i, j := range js {
		out[i] = q.view(j)
	}
	return out, nil
}

// Workers is how many jobs can run at once across every pool.
func (q *Queue) Workers() int {
	n := 0
	for _, size := range q.pools {
		n += size
	}
	return n
}

// errFinishing ends Enqueue's transaction for a Rerun job that is
// finishing: the request waits for it to end, then queues its own.
var errFinishing = errors.New("the job is finishing")

// runAgain marks a running Rerun job to run again once its handler ends.
// Past its last look (finishing), it returns the channel closed once the job
// has ended instead. A job this worker isn't running (claimed a moment ago)
// is joined, as any job is.
func (q *Queue) runAgain(id int64) <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	if ch, ok := q.finishing[id]; ok {
		if metFinishing != nil {
			metFinishing(id)
		}
		return ch
	}
	if _, running := q.running[id]; running {
		q.again[id] = true
	}
	return nil
}

// takeAgain says whether a Rerun job was asked for while it ran, and
// clears the mark; when it wasn't, the job is finishing from here on, and a
// request that comes now waits for it to end and queues its own (runAgain).
func (q *Queue) takeAgain(id int64) bool {
	q.mu.Lock()
	if q.again[id] {
		delete(q.again, id)
		q.mu.Unlock()
		return true
	}
	q.finishing[id] = make(chan struct{})
	q.mu.Unlock()
	if beforeFinish != nil {
		beforeFinish(id)
	}
	return false
}

// beforeFinish lets a test act in a Rerun job's finishing window, and
// metFinishing tells it a request met that window.
var beforeFinish, metFinishing func(id int64)
