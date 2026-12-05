package forecast

import (
	"context"
	"fmt"

	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// Register adds the storm-warning evaluation job, in a pool of its own so
// it never waits behind slow metadata refreshes (v0.2.4).
// The job is a Rerun job (item 159 A-2's class): asked for while it runs,
// it runs again before it finishes, so no change is joined to a run that
// had already read the state.
func (s *Service) Register(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: "storm_warnings", Label: "Storm warnings", Pool: "forecast", Handler: s.job, Rerun: true})
	s.again = func(ctx context.Context) {
		if _, _, err := q.Enqueue(ctx, "storm_warnings", nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem}); err != nil && ctx.Err() == nil {
			s.Log.Warn("storm warnings: ask for another run", "err", err)
		}
	}
}

// Changed records a change the storm rules read (a title added or edited,
// an indexer's health). Call it when the change happens, before queueing
// an evaluation: the job queue folds a new storm_warnings job into one
// already running, and that run may have read the state before the change,
// so it evaluates again before it finishes (phase 9).
func (s *Service) Changed() { s.changes.Add(1) }

// maxReruns bounds the re-evaluations of one run under constant change;
// the next change queues another run anyway.
const maxReruns = 5

func (s *Service) job(ctx context.Context, r *jobs.Run) error {
	opened := 0
	for i := 0; ; i++ {
		seen := s.changes.Load()
		n, err := s.Evaluate(ctx)
		if err != nil {
			return err
		}
		opened += n
		if s.changes.Load() == seen {
			break
		}
		if i == maxReruns {
			// Still changing: this run stops here, and the queue runs it once
			// more for the changes it hasn't read; none is dropped (v0.4.4,
			// item 159 A-2's neighbour).
			s.Log.Info("storm warnings: still changing after several passes; one more run reads the rest", "passes", i+1)
			if s.again != nil {
				s.again(ctx)
			}
			break
		}
	}
	ws, err := s.Warnings(ctx)
	if err != nil {
		return err
	}
	open := 0
	for _, w := range ws {
		if w.Status == "open" {
			open++
		}
	}
	r.Progress(ctx, 1, fmt.Sprintf("%d storm warnings open · %d new", open, opened))
	return nil
}
