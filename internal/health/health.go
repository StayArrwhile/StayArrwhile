// Package health gathers the System screen's health checks (phase 9).
//
// Providers are cheap: they read state other services keep (the indexer
// back-off, the last queue poll, a cached probe) and run on every request.
// Probes reach out (a media server, the recycle bin's size on disk) and run
// from the health_checks job every few minutes and when the owner presses
// "Check now". Every check says what is wrong in plain words, with a link to
// where it is fixed.
package health

import (
	"context"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// Tones, with the symbol each one shows.
const (
	OK    = "ok"    // ●
	Warn  = "warn"  // ▲
	Error = "error" // ✕
)

// Check is one row on the System screen.
type Check struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Title  string `json:"title"`
	Detail string `json:"detail"`
	State  string `json:"state"`
	Tone   string `json:"tone"`
	Fix    string `json:"fix,omitempty"`
	Href   string `json:"href,omitempty"`
	// RetryIndexerID offers "Try now" for a resting indexer (item 60): the
	// System screen lifts its rest and tests it.
	RetryIndexerID int64 `json:"retryIndexerId,omitempty"`
	// Resting: an indexer resting until a time (a back-off, a query limit).
	// It heals itself, so it isn't counted in Needs you (v0.3.3).
	Resting bool `json:"resting,omitempty"`
}

// Provider returns checks from state already at hand.
type Provider func(ctx context.Context) []Check

// Probe refreshes state that needs a call out; it must respect ctx.
type Probe func(ctx context.Context)

// Registry runs providers and probes.
type Registry struct {
	Bus *events.Bus
	Log *slog.Logger
	Now func() time.Time
	// ProbeTimeout bounds each probe (default 15 s).
	ProbeTimeout time.Duration

	mu        sync.Mutex
	providers []Provider
	probes    []Probe
	lastSig   string
	problems  int
	checked   bool
	last      []Check
	lastAt    time.Time
	probedAt  time.Time
	probing   sync.Mutex
}

// Provide adds a provider; checks appear in the order providers were added.
func (r *Registry) Provide(p Provider) {
	r.mu.Lock()
	r.providers = append(r.providers, p)
	r.mu.Unlock()
}

// AddProbe adds a probe.
func (r *Registry) AddProbe(p Probe) {
	r.mu.Lock()
	r.probes = append(r.probes, p)
	r.mu.Unlock()
}

var rank = map[string]int{Error: 0, Warn: 1, OK: 2}

// Checks runs every provider. Problems come first (errors, then warnings),
// each group keeping the providers' order. A change in the set of problems
// publishes health.changed.
func (r *Registry) Checks(ctx context.Context) []Check {
	r.mu.Lock()
	ps := append([]Provider{}, r.providers...)
	r.mu.Unlock()
	out := []Check{}
	for _, p := range ps {
		out = append(out, p(ctx)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Tone] < rank[out[j].Tone] })
	var sig strings.Builder
	problems := 0
	for _, c := range out {
		if c.Tone != OK {
			sig.WriteString(c.ID + ":" + c.Tone + ";")
			// A resting indexer comes back by itself: not a problem (v0.3.3).
			if !c.Resting {
				problems++
			}
		}
	}
	r.mu.Lock()
	changed := sig.String() != r.lastSig
	r.lastSig, r.problems, r.checked = sig.String(), problems, true
	r.last, r.lastAt = out, r.now()
	r.mu.Unlock()
	if changed && r.Bus != nil {
		r.Bus.Publish(events.HealthChanged, events.Admins, map[string]any{"problems": problems})
	}
	return out
}

// Problems is how many checks needed a look at the last run (the sidebar's
// System count). Before any run it runs the checks once.
func (r *Registry) Problems(ctx context.Context) int {
	r.mu.Lock()
	n, ok := r.problems, r.checked
	r.mu.Unlock()
	if !ok {
		cs := r.Checks(ctx)
		n = 0
		for _, c := range cs {
			if c.Tone != OK && !c.Resting {
				n++
			}
		}
	}
	return n
}

func (r *Registry) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Cached returns the checks from the last run if it is under a minute
// old, else runs them (the Overview's Needs you reads this).
func (r *Registry) Cached(ctx context.Context) []Check {
	r.mu.Lock()
	last, at := r.last, r.lastAt
	r.mu.Unlock()
	if last != nil && r.now().Sub(at) < time.Minute {
		return last
	}
	return r.Checks(ctx)
}

// ProbedAt is when the probes last finished.
func (r *Registry) ProbedAt() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.probedAt
}

// RunProbes runs every probe (one run at a time), then the checks.
func (r *Registry) RunProbes(ctx context.Context) []Check {
	r.probing.Lock()
	r.mu.Lock()
	ps := append([]Probe{}, r.probes...)
	r.mu.Unlock()
	timeout := r.ProbeTimeout
	if timeout == 0 {
		timeout = 15 * time.Second
	}
	var wg sync.WaitGroup
	for _, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			p(pctx)
		}()
	}
	wg.Wait()
	r.mu.Lock()
	if r.Now != nil {
		r.probedAt = r.Now()
	} else {
		r.probedAt = time.Now()
	}
	r.mu.Unlock()
	r.probing.Unlock()
	return r.Checks(ctx)
}

// Register adds the health_checks job.
func (r *Registry) Register(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: "health_checks", Label: "Health checks", Pool: "system", Handler: func(ctx context.Context, run *jobs.Run) error {
		run.Progress(ctx, 0.2, "Checking connections, folders and sources")
		checks := r.RunProbes(ctx)
		problems := 0
		for _, c := range checks {
			if c.Tone != OK {
				problems++
			}
		}
		msg := "All checks pass"
		switch problems {
		case 0:
		case 1:
			msg = "1 check needs a look"
		default:
			msg = strconv.Itoa(problems) + " checks need a look"
		}
		run.Progress(ctx, 1, strconv.Itoa(len(checks))+" checks · "+msg)
		return nil
	}})
}
