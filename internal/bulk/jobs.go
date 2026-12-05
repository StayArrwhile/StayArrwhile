package bulk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// followArgs is the bulk_change job: the Activity line of a bulk change,
// and the slow part of it.
type followArgs struct {
	Kind        string  `json:"kind"`
	Action      string  `json:"action"`
	IDs         []int64 `json:"ids,omitempty"`
	Summary     string  `json:"summary"`
	DeleteFiles bool    `json:"deleteFiles,omitempty"`
	// RootFolderID is where a move takes them (item 104).
	RootFolderID int64 `json:"rootFolderId,omitempty"`
}

// Register adds the bulk_change and move_titles jobs.
func (s *Service) Register(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: JobKind, Label: "Bulk change", Pool: "metadata", Handler: s.follow})
	q.Register(jobs.Kind{Name: MoveJobKind, Label: "Move titles", Pool: MovePool, Handler: s.moveTitles})
}

// Refresher re-reads titles' metadata (the library services).
type Refresher struct {
	Film   func(ctx context.Context, id int64) error
	Series func(ctx context.Context, id int64) error
	Artist func(ctx context.Context, id int64) error
	// Delete removes a title from the library (files are the job's).
	DeleteFilm   func(ctx context.Context, id int64) error
	DeleteSeries func(ctx context.Context, id int64) error
	DeleteArtist func(ctx context.Context, id int64) error
	// Removing takes a title's turn before it is removed (item 156 M-3):
	// an error (a 409 Problem) while it is being moved. Nil: no turns.
	Removing func(ctx context.Context, kind string, id int64) (func(), error)
}

func (s *Service) follow(ctx context.Context, r *jobs.Run) error {
	var a followArgs
	if err := r.Args(&a); err != nil {
		return err
	}
	switch a.Action {
	case ActProfile:
		r.Progress(ctx, 1, a.Summary+s.recheck(ctx, a))
	case ActSearch:
		r.Progress(ctx, 1, a.Summary+s.search(ctx, a))
	case ActRefresh:
		s.each(ctx, r, a, "refreshed", func(id int64) error {
			f := map[string]func(context.Context, int64) error{Films: s.Do.Film, Series: s.Do.Series, Artists: s.Do.Artist}[a.Kind]
			if f == nil {
				return errors.New("can't refresh these")
			}
			return f(ctx, id)
		})
	case ActDelete:
		s.each(ctx, r, a, "removed", func(id int64) error { return s.remove(ctx, a, id) })
		if s.Bus != nil {
			s.Bus.Publish(library.EventItemDeleted, events.Everyone, library.ItemEvent{Kind: a.Kind})
		}
	default:
		r.Progress(ctx, 1, a.Summary)
	}
	return nil
}

// each runs f for every title with progress, and sums up.
func (s *Service) each(ctx context.Context, r *jobs.Run, a followArgs, done string, f func(id int64) error) {
	failed := 0
	for i, id := range a.IDs {
		if ctx.Err() != nil {
			r.Progress(ctx, float64(i)/float64(len(a.IDs)), fmt.Sprintf("%s · stopped after %d of %d", a.Summary, i, len(a.IDs)))
			return
		}
		if err := f(id); err != nil {
			failed++
			s.Log.Warn("bulk change", "action", a.Action, "kind", a.Kind, "id", id, "err", err)
		}
		r.Progress(ctx, float64(i+1)/float64(len(a.IDs)), fmt.Sprintf("%s · %d of %d", a.Summary, i+1, len(a.IDs)))
	}
	msg := fmt.Sprintf("%s · %d %s", a.Summary, len(a.IDs)-failed, done)
	if failed > 0 {
		msg += fmt.Sprintf(" · %d couldn't be (see the log)", failed)
	}
	r.Progress(ctx, 1, msg)
}

// remove takes one title out of the library, its files to the recycle
// bin first when asked.
func (s *Service) remove(ctx context.Context, a followArgs, id int64) error {
	if s.Do.Removing != nil {
		unlock, err := s.Do.Removing(ctx, a.Kind, id)
		if err != nil {
			return err
		}
		defer unlock()
	}
	switch a.Kind {
	case Films:
		if a.DeleteFiles && s.Recycle != nil {
			f, err := s.DB.Q.GetFilm(ctx, id)
			if err != nil {
				return err
			}
			if f.FileID != nil {
				if mf, err := s.DB.Q.GetMediaFile(ctx, *f.FileID); err == nil {
					if _, err := s.Recycle(ctx, filepath.FromSlash(f.Path), filepath.FromSlash(mf.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
						return fmt.Errorf("recycle %s: %w", mf.Path, err)
					}
					if err := s.DB.Q.DeleteMediaFile(ctx, mf.ID); err != nil {
						return fmt.Errorf("forget %s (it is in the recycle bin): %w", mf.Path, err)
					}
				}
			}
		}
		return s.Do.DeleteFilm(ctx, id)
	case Series:
		if a.DeleteFiles && s.Recycle != nil {
			sr, err := s.DB.Q.GetSeries(ctx, id)
			if err != nil {
				return err
			}
			files, _ := s.DB.Q.ListSeriesFiles(ctx, id)
			for _, f := range files {
				if _, err := s.Recycle(ctx, filepath.FromSlash(sr.Path), filepath.FromSlash(f.Path)); err != nil && !errors.Is(err, os.ErrNotExist) {
					return fmt.Errorf("recycle %s: %w", f.Path, err)
				}
			}
		}
		return s.Do.DeleteSeries(ctx, id)
	}
	return s.Do.DeleteArtist(ctx, id)
}

// recheck is the decision engine's look at films moved to a profile:
// those below its cutoff go first in the next upgrade search, paced, never
// a search storm.
func (s *Service) recheck(ctx context.Context, a followArgs) string {
	if a.Kind != Films || len(a.IDs) == 0 {
		return " · checked against it at the next missing and upgrade searches"
	}
	profiles := map[int64]decision.Profile{}
	meets, below, none := 0, 0, 0
	for _, id := range a.IDs {
		f, err := s.DB.Q.GetFilm(ctx, id)
		if err != nil {
			continue
		}
		if f.FileID == nil {
			none++
			continue
		}
		mf, err := s.DB.Q.GetMediaFile(ctx, *f.FileID)
		if err != nil {
			none++
			continue
		}
		p, ok := profiles[f.ProfileID]
		if !ok {
			if p, err = s.Profiles.Get(ctx, f.ProfileID); err != nil {
				continue
			}
			profiles[f.ProfileID] = p
		}
		if decision.CutoffMet(p, &decision.ExistingFile{QualityID: int(mf.QualityID), CFScore: int(mf.CfScore)}) || !p.UpgradeAllowed {
			meets++
			continue
		}
		below++
		_ = s.DB.Q.ResetFilmLastSearch(ctx, id)
	}
	out := ""
	if meets > 0 {
		out += fmt.Sprintf(" · %d meet its cutoff", meets)
	}
	if below > 0 {
		out += fmt.Sprintf(" · %d below it go first in the upgrade search (%s)", below, s.upgradePace())
	}
	if none > 0 {
		out += fmt.Sprintf(" · %d with no file stay with the missing search", none)
	}
	return out
}

// search hands the titles to Search wanted (films, series) or the artist
// search, one after another.
func (s *Service) search(ctx context.Context, a followArgs) string {
	if s.Jobs == nil {
		return ""
	}
	switch a.Kind {
	case Films, Series:
		if _, _, err := s.Jobs.Enqueue(ctx, "wanted_search", map[string]any{"kind": a.Kind, "ids": a.IDs},
			jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10}); err != nil {
			return " · the search couldn't be queued: " + err.Error()
		}
	default:
		for _, id := range a.IDs {
			if _, _, err := s.Jobs.Enqueue(ctx, "artist_search", map[string]any{"artistId": id},
				jobs.EnqueueOptions{Trigger: jobs.TriggerManual, Priority: 10}); err != nil {
				return " · the search couldn't be queued: " + err.Error()
			}
		}
	}
	return " · one after another (see Search wanted in Activity)"
}
