package acquire

import (
	"context"
	"errors"
	"fmt"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

// wantedSearch searches exactly the films, series or albums a list shows
// ("Search all wanted (N)" on Films, Series and Music; field-notes items
// 17 and 18). Each one is an ordinary automatic search, so the indexers'
// own limits and the delay profiles apply as they do to the schedule.
func (j *Jobs) wantedSearch(ctx context.Context, r *jobs.Run) error {
	var a struct {
		Kind string  `json:"kind"`
		IDs  []int64 `json:"ids"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	noun := map[string]string{"film": "films", "series": "series", "album": "albums"}[a.Kind]
	if noun == "" {
		return jobs.Permanent(fmt.Errorf("unknown kind %q", a.Kind))
	}
	if a.Kind == "series" && j.S.Series == nil || a.Kind == "album" && j.S.Music == nil {
		return jobs.Permanent(fmt.Errorf("%s aren't set up", noun))
	}
	grabbed, failed := 0, 0
	for i, id := range a.IDs {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		title, got, err := j.searchOneWanted(ctx, a.Kind, id)
		var nc downloads.ErrNoClient
		if errors.As(err, &nc) {
			return jobs.Permanent(err) // nothing can be grabbed: stop at once
		}
		if err != nil {
			failed++
			j.S.Log.Warn("wanted search", "kind", a.Kind, "id", id, "err", err)
		}
		if got {
			grabbed++
		}
		r.Progress(ctx, float64(i+1)/float64(len(a.IDs)), fmt.Sprintf("%d of %d · %s", i+1, len(a.IDs), title))
	}
	msg := fmt.Sprintf("Searched %d wanted %s · %d grabbed", len(a.IDs), noun, grabbed)
	if failed > 0 {
		msg += fmt.Sprintf(" · %d couldn't be searched (see the log)", failed)
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func (j *Jobs) searchOneWanted(ctx context.Context, kind string, id int64) (title string, grabbed bool, err error) {
	switch kind {
	case "film":
		f, err := j.S.DB.Q.GetFilm(ctx, id)
		if err != nil {
			return fmt.Sprintf("film %d", id), false, err
		}
		res, err := j.S.Auto(ctx, id)
		return f.Title, err == nil && res.Grabbed != "", err
	case "series":
		sr, err := j.S.Series.Get(ctx, id)
		if err != nil {
			return fmt.Sprintf("series %d", id), false, err
		}
		res, err := j.S.AutoSeries(ctx, id, nil)
		return sr.Title, err == nil && len(res.Grabbed) > 0, err
	default:
		al, err := j.S.Music.Album(ctx, id)
		if err != nil {
			return fmt.Sprintf("album %d", id), false, err
		}
		res, err := j.S.autoAlbum(ctx, id, passWait) // a list of albums is a pass
		return al.Title, err == nil && res.Grabbed != "", err
	}
}
