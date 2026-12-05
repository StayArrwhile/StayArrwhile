package app

import (
	"context"
	"errors"
	"fmt"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
)

// JobFilmCollections reads the collection of every film that was added
// before v0.3.2 stored them (field notes F24: the Films page's Collections
// row). It runs once after the upgrade, for films only: one cached TMDB
// call a film, through the usual limiter. A new film gets its collection
// when it is added, and the scheduled metadata refresh keeps them current.
const JobFilmCollections = "film_collections"

func (a *App) registerCollections() {
	a.Jobs.Register(jobs.Kind{Name: JobFilmCollections, Label: "Read film collections", Pool: "metadata", Handler: a.filmCollections})
}

// QueueFilmCollections queues the catch-up when there are films whose
// collection was never looked up and TMDB can be asked.
func (a *App) QueueFilmCollections(ctx context.Context) {
	n, err := a.DB.Q.CountFilmsNeverCheckedForCollection(ctx)
	if err != nil || n == 0 {
		return
	}
	if k, err := a.Secrets.Get(ctx, TMDBKeyRef); err != nil || k == "" {
		return
	}
	if _, _, err := a.Jobs.Enqueue(ctx, JobFilmCollections, nil, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: -5}); err != nil && ctx.Err() == nil {
		a.Log.Warn("queue the film collections catch-up", "err", err)
	}
}

func (a *App) filmCollections(ctx context.Context, r *jobs.Run) error {
	films, err := a.DB.Q.ListFilmsNeverCheckedForCollection(ctx)
	if err != nil {
		return err
	}
	failed := 0
	for i, f := range films {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch _, err := a.Films.Refresh(ctx, f.ID); {
		case errors.Is(err, tmdb.ErrNoKey):
			return jobs.Permanent(err)
		case errors.Is(err, tmdb.ErrNotFound):
			// TMDB no longer has it: nothing to look up, now or later.
			_ = a.DB.Q.SetFilmCollection(ctx, dbgen.SetFilmCollectionParams{ID: f.ID, Now: a.Clock.Now().UnixMilli()})
		case err != nil:
			failed++
		}
		r.Progress(ctx, float64(i+1)/float64(len(films)), fmt.Sprintf("%d of %d · %s", i+1, len(films), f.Title))
	}
	msg := fmt.Sprintf("Read the collection of %d films", len(films)-failed)
	if failed > 0 {
		msg += fmt.Sprintf(" · %d couldn't be read and are tried with the next metadata refresh", failed)
	}
	r.Progress(ctx, 1, msg)
	return nil
}
