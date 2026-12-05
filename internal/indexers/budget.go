package indexers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
)

// flareMargin is what an indexer routed through FlareSolverr gets beyond
// FlareSolverr's own timeout: the request before the challenge and the
// one after it.
const flareMargin = 15 * time.Second

// flareCap is the longest an indexer routed through FlareSolverr may take
// in all, waits in the queue included, so nothing hangs for good.
const flareCap = 10 * time.Minute

// budgetFor is how long one indexer gets to answer a search (v0.4.0, item
// 67): its own timeout if it has one; else, routed through FlareSolverr,
// FlareSolverr's timeout plus a margin; else the search timeout. queued
// says the time it waits in StayArrwhile's FlareSolverr queue isn't
// counted.
func (s *Service) budgetFor(ctx context.Context, r dbgen.Indexer, def time.Duration) (budget time.Duration, queued bool) {
	fs := r.Flaresolverr != 0 && s.FlareSolverr.URL(ctx) != ""
	switch {
	case r.SearchTimeoutS > 0:
		return time.Duration(r.SearchTimeoutS) * time.Second, fs
	case fs:
		return max(def, s.Options(ctx).FlareSolverr.TimeoutDuration()+flareMargin), true
	}
	return def, false
}

// withBudget gives ctx one indexer's search budget. For an indexer
// routed through FlareSolverr the budget is a stopwatch that stops while
// a request waits in the FlareSolverr queue; otherwise it is a deadline,
// and each request also gets the budget to answer (httpx.WithAnswerTime).
func (s *Service) withBudget(ctx context.Context, r dbgen.Indexer, def time.Duration) (context.Context, context.CancelFunc, time.Duration) {
	budget, queued := s.budgetFor(ctx, r, def)
	if !queued {
		cctx, cancel := context.WithTimeout(ctx, searchBudget(budget))
		return httpx.WithAnswerTime(cctx, budget), cancel, budget
	}
	capped, cancelCap := context.WithTimeout(ctx, flareCap)
	sw := newStopwatch(capped, budget)
	return flaresolverr.WithQueueClock(sw, sw), func() { sw.stop(); cancelCap() }, budget
}

// stopwatch is a context that runs out once it has been running for d,
// not counting the time it was told to wait (FlareSolverr's queue). Its
// Err is context.DeadlineExceeded then, so a search reads it as "didn't
// answer in time", like any deadline.
type stopwatch struct {
	context.Context
	cancel context.CancelCauseFunc

	mu      sync.Mutex
	left    time.Duration
	started time.Time
	timer   *time.Timer
	waiting int
	expired bool
}

func newStopwatch(parent context.Context, d time.Duration) *stopwatch {
	ctx, cancel := context.WithCancelCause(parent)
	s := &stopwatch{Context: ctx, cancel: cancel, left: d, started: time.Now()}
	s.timer = time.AfterFunc(d, s.expire)
	return s
}

func (s *stopwatch) expire() {
	s.mu.Lock()
	if s.waiting > 0 {
		s.mu.Unlock()
		return
	}
	s.expired = true
	s.mu.Unlock()
	// With a cause: the requests under it see only "canceled" (item 132,
	// R8-3; timedOut reads the cause).
	s.cancel(context.DeadlineExceeded)
}

// Err is DeadlineExceeded once the time has run out.
func (s *stopwatch) Err() error {
	s.mu.Lock()
	exp := s.expired
	s.mu.Unlock()
	if exp {
		return context.DeadlineExceeded
	}
	return s.Context.Err()
}

// Waiting stops the clock (flaresolverr.QueueClock).
func (s *stopwatch) Waiting() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting == 0 && !s.expired {
		if s.timer.Stop() {
			s.left -= time.Since(s.started)
		} else {
			s.left = 0 // it ran out just now
		}
	}
	s.waiting++
}

// Going starts it again with what was left.
func (s *stopwatch) Going() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting--
	if s.waiting == 0 && !s.expired {
		s.started = time.Now()
		s.timer = time.AfterFunc(max(s.left, 0), s.expire)
	}
}

func (s *stopwatch) stop() {
	s.mu.Lock()
	s.timer.Stop()
	s.mu.Unlock()
	s.cancel(nil)
}

// timedOut turns err into a timeout when ctx ran out of its search budget.
// A FlareSolverr-routed indexer's stopwatch cancels its requests when the
// time is up, and they then say "context canceled", which reads as the
// caller going away: no failure was recorded, no rest, and the test said
// "context canceled" (field notes item 132, R8-3).
func timedOut(ctx context.Context, err error) error {
	if err != nil && errors.Is(err, context.Canceled) && errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
		return fmt.Errorf("didn't answer in time: %w", context.DeadlineExceeded)
	}
	return err
}
