package acquire

import (
	"context"
	"errors"
	"fmt"

	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// JobFitReplace searches for copies that fit over the files a person asked
// to be replaced (a Needs you card's Replace, Select mode's), a few at a
// time: at most MaxReplacesInFlight replacements download at once, so a
// library's worth of big files doesn't fill the line or the disk in one go.
// The autopilot queues it again while files wait.
const JobFitReplace = "fit_replace"

// MaxReplacesInFlight is the most replacements on their way at once.
const MaxReplacesInFlight = 5

func (j *Jobs) registerFit(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: JobFitReplace, Label: "Replace files that don't fit", Pool: "search", Handler: j.fitReplace})
}

func (j *Jobs) fitReplace(ctx context.Context, r *jobs.Run) error {
	ms, err := j.S.Profiles.Misfits(ctx)
	if err != nil {
		return err
	}
	var wanted []library.Misfit
	for _, m := range ms {
		if m.ReplaceWanted > 0 && !m.Fit.Kept {
			wanted = append(wanted, m)
		}
	}
	if len(wanted) == 0 {
		r.Progress(ctx, 1, "No files are waiting for a copy that fits")
		return nil
	}
	n, err := j.S.DB.Q.CountReplacesInFlight(ctx)
	if err != nil {
		return err
	}
	room := MaxReplacesInFlight - int(n)
	if room <= 0 {
		r.Progress(ctx, 1, fmt.Sprintf("%d replacements are on their way; %d files wait for them", n, len(wanted)))
		return nil
	}
	searched, grabbed := 0, 0
	for _, m := range wanted {
		if ctx.Err() != nil || grabbed >= room {
			break
		}
		res, err := j.replaceOne(ctx, m)
		searched++
		switch {
		case errors.Is(err, ErrFits):
			_ = j.S.Profiles.Searched(ctx, m.FileID, "") // it fits now: nothing to do
		case err != nil:
			j.S.Log.Warn("search for a copy that fits", "file_id", m.FileID, "title", m.Title, "err", err)
		case res.Grabbed != "":
			grabbed++
		}
		r.Progress(ctx, float64(searched)/float64(len(wanted)), fmt.Sprintf("%d of %d · %s", searched, len(wanted), m.Title))
	}
	r.Progress(ctx, 1, fmt.Sprintf("Searched %d files that don't fit · %d copies grabbed · %d wait", searched, grabbed, len(wanted)-searched))
	return nil
}

func (j *Jobs) replaceOne(ctx context.Context, m library.Misfit) (ReplaceResult, error) {
	opts := ReplaceOptions{Lower: m.ReplaceWanted == 2}
	if m.Kind == "episode" {
		return j.S.AutoReplaceEpisodes(ctx, m.SeriesID, m.FileID, opts)
	}
	return j.S.AutoReplace(ctx, m.FilmID, opts)
}
