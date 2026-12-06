package app

import (
	"context"
	"fmt"
	"sync"

	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// JobRescoreFiles scores every film and episode file again with its
// title's current profile and custom formats (audit R1-8). It is queued
// when a custom format or a profile's scores change, and once after the
// upgrade to v0.4.3, whose files were scored when they were grabbed.
const JobRescoreFiles = "rescore_files"

// rescoredKey records that the one-off re-score after the upgrade ran. A
// migration that changes scores clears it to have the files scored again
// at the next start (00040, v0.4.5: the Upscaled and Interpolated formats).
const rescoredKey = "files.rescored_v043"

func (a *App) registerRescore() {
	a.Jobs.Register(jobs.Kind{Name: JobRescoreFiles, Label: "Score files again", Pool: "system", Handler: a.rescoreFiles, Rerun: true})
	a.Profiles.OnScoresChanged = a.queueRescore
	a.rescore.enqueue = func(ctx context.Context, args any) (jobs.View, bool, error) {
		return a.Jobs.Enqueue(ctx, JobRescoreFiles, args, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: -5})
	}
}

// queueRescore has the files scored again after a change.
func (a *App) queueRescore(ctx context.Context) {
	if err := a.rescore.changed(ctx); err != nil && ctx.Err() == nil {
		a.Log.Warn("queue scoring files again", "err", err)
	}
}

// QueueRescoreOnce queues the re-score once after the upgrade, when the
// library has files.
func (a *App) QueueRescoreOnce(ctx context.Context) {
	var done bool
	if err := a.Settings.LoadJSON(ctx, rescoredKey, &done); err == nil && done {
		return
	}
	if n, err := a.DB.Q.CountScoredFiles(ctx); err != nil || n == 0 {
		return
	}
	a.queueRescore(ctx)
}

func (a *App) rescoreFiles(ctx context.Context, r *jobs.Run) error {
	changed, err := a.rescore.run(ctx, func(ctx context.Context) (int, error) {
		return a.Profiles.RescoreFiles(ctx, func(done, total int) {
			r.Progress(ctx, float64(done)/float64(max(total, 1)), fmt.Sprintf("%d of %d files", done, total))
		})
	})
	if err != nil {
		return err
	}
	_ = a.Settings.SaveJSON(ctx, rescoredKey, true)
	r.Progress(ctx, 1, fmt.Sprintf("%d %s scored differently now", changed, map[bool]string{true: "file", false: "files"}[changed == 1]))
	return nil
}

// rescorer keeps the files' scores in step with every change (item 159
// A-2). A pass reads each profile once, at its first file, so a change
// saved while a pass runs is missed by it; and the job queue joins a new
// request to the job already running. So every change counts (gen), a run
// passes again until no change came in during its last pass, and a change
// that comes once the run's last pass has ended, while the job is still
// finishing, queues a job of its own.
type rescorer struct {
	mu   sync.Mutex
	gen  int64 // changes so far
	open int   // runs that will still look at gen before they end

	enqueue func(ctx context.Context, args any) (jobs.View, bool, error)
}

// rescoreAgain tells a job queued beside one that is finishing from it: the
// queue joins identical jobs that are queued or running.
type rescoreAgain struct {
	Again int `json:"again"`
}

// changed counts a change and makes sure a pass after it runs.
func (s *rescorer) changed(ctx context.Context) error {
	s.mu.Lock()
	s.gen++
	covered := s.open > 0
	s.mu.Unlock()
	if covered {
		return nil // a running job passes again once its pass ends
	}
	// A queued job reads every profile when it starts. A running one has
	// passed for the last time and is finishing: queue another beside it
	// (the system pool runs two jobs at most, so a third name is free).
	for n := 0; n < 3; n++ {
		var args any
		if n > 0 {
			args = rescoreAgain{Again: n}
		}
		v, created, err := s.enqueue(ctx, args)
		if err != nil || created || v.Status != jobs.StatusRunning {
			return err
		}
	}
	return nil
}

// run passes over the files until no change came in during a pass, and
// says how many scores changed.
func (s *rescorer) run(ctx context.Context, pass func(context.Context) (int, error)) (int, error) {
	s.mu.Lock()
	s.open++
	gen := s.gen
	s.mu.Unlock()
	open := true
	defer func() {
		if open {
			s.mu.Lock()
			s.open--
			s.mu.Unlock()
		}
	}()
	total := 0
	for {
		n, err := pass(ctx)
		total += n
		if err != nil {
			return total, err
		}
		s.mu.Lock()
		if s.gen == gen {
			s.open--
			open = false
			s.mu.Unlock()
			return total, nil
		}
		gen = s.gen
		s.mu.Unlock()
	}
}
