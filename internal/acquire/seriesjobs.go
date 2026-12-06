package acquire

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/system"
)

func (j *Jobs) registerSeries(q *jobs.Queue) {
	q.Register(jobs.Kind{Name: "series_search", Label: "Series search", Pool: "search", Handler: j.seriesSearch, Rerun: true})
	q.Register(jobs.Kind{Name: "episode_search", Label: "Episode search", Pool: "search", Handler: j.episodeSearch, Rerun: true})
	q.Register(jobs.Kind{Name: "season_search", Label: "Season search", Pool: "search", Handler: j.seasonSearch, Rerun: true})
	q.Register(jobs.Kind{Name: "refresh_series", Label: "Refresh series", Pool: "metadata", Handler: j.refreshSeries})
}

func (j *Jobs) runSeriesSearch(ctx context.Context, r *jobs.Run, seriesID int64, ids []int64) error {
	sr, err := j.S.Series.Get(ctx, seriesID)
	if errors.Is(err, library.ErrNotFound) {
		return jobs.Permanent(fmt.Errorf("series %d isn't in the library", seriesID))
	}
	if err != nil {
		return err
	}
	r.Progress(ctx, 0.1, "Searching indexers for "+sr.Title)
	res, err := j.S.AutoSeries(ctx, seriesID, ids)
	if err != nil {
		var nc downloads.ErrNoClient
		if errors.As(err, &nc) {
			return jobs.Permanent(err)
		}
		return err
	}
	msg := fmt.Sprintf("%s · %s · %d found · %d acceptable", sr.Title, strings.Join(res.Plan, ", "), res.Found, res.Accepted)
	switch {
	case len(res.Grabbed) > 0:
		msg += " · grabbed " + strings.Join(res.Grabbed, ", ")
	case len(res.Pending) > 0:
		msg += " · holding " + strings.Join(res.Pending, ", ") + " for the delay profile"
	case res.Reason != "":
		msg += " · " + res.Reason
	}
	r.Progress(ctx, 1, msg)
	return nil
}

func (j *Jobs) seriesSearch(ctx context.Context, r *jobs.Run) error {
	var a struct {
		SeriesID int64 `json:"seriesId"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	return j.runSeriesSearch(ctx, r, a.SeriesID, nil)
}

func (j *Jobs) episodeSearch(ctx context.Context, r *jobs.Run) error {
	ctx = retryCtx(ctx, r)
	var a struct {
		SeriesID   int64   `json:"seriesId"`
		EpisodeIDs []int64 `json:"episodeIds"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	if a.SeriesID == 0 && len(a.EpisodeIDs) > 0 {
		if e, err := j.S.DB.Q.GetEpisode(ctx, a.EpisodeIDs[0]); err == nil {
			a.SeriesID = e.SeriesID
		}
	}
	if a.EpisodeIDs == nil {
		a.EpisodeIDs = []int64{}
	}
	return j.runSeriesSearch(ctx, r, a.SeriesID, a.EpisodeIDs)
}

func (j *Jobs) seasonSearch(ctx context.Context, r *jobs.Run) error {
	var a struct {
		SeriesID int64 `json:"seriesId"`
		Season   int64 `json:"season"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	eps, err := j.S.DB.Q.ListEpisodes(ctx, a.SeriesID)
	if err != nil {
		return err
	}
	ids := []int64{}
	for _, e := range eps {
		if e.SeasonNumber == a.Season && e.Monitored != 0 && e.FileID == nil {
			ids = append(ids, e.ID)
		}
	}
	if len(ids) == 0 {
		r.Progress(ctx, 1, fmt.Sprintf("Season %d has nothing missing", a.Season))
		return nil
	}
	return j.runSeriesSearch(ctx, r, a.SeriesID, ids)
}

func (j *Jobs) refreshSeries(ctx context.Context, r *jobs.Run) error {
	var a struct {
		SeriesID int64 `json:"seriesId"`
	}
	if err := r.Args(&a); err != nil {
		return err
	}
	sr, err := j.S.Series.Refresh(ctx, a.SeriesID)
	if err != nil {
		return err
	}
	j.afterRefresh(ctx)
	j.refreshed(ctx, "series", a.SeriesID)
	r.Progress(ctx, 1, "Refreshed "+sr.Title)
	return nil
}

// afterRefresh re-evaluates storm warnings (DECISION-ENGINE §10).
func (j *Jobs) afterRefresh(ctx context.Context) {
	if j.AfterRefresh != nil {
		j.AfterRefresh(ctx)
	}
}

func (j *Jobs) refreshed(ctx context.Context, kind string, id int64) {
	if j.Refreshed != nil {
		j.Refreshed(ctx, kind, id)
	}
}

// missingSeries searches wanted episodes, a batch at a time, series by series.
func (j *Jobs) missingSeries(ctx context.Context, r *jobs.Run) (searched, grabbed int, err error) {
	wanted, err := j.S.DB.Q.ListWantedEpisodes(ctx, dbgen.ListWantedEpisodesParams{Now: j.S.Clock.Now().UnixMilli(), Lim: int64(j.MissingBatch)})
	if err != nil {
		return 0, 0, fmt.Errorf("list wanted episodes: %w", err)
	}
	bySeries := map[int64][]int64{}
	var order []int64
	for _, e := range wanted {
		if _, ok := bySeries[e.SeriesID]; !ok {
			order = append(order, e.SeriesID)
		}
		bySeries[e.SeriesID] = append(bySeries[e.SeriesID], e.ID)
	}
	for i, id := range order {
		if ctx.Err() != nil {
			return searched, grabbed, ctx.Err()
		}
		title := fmt.Sprintf("series %d", id)
		if sr, err := j.S.Series.Get(ctx, id); err == nil {
			title = sr.Title
		}
		r.Progress(ctx, 0.3*float64(i)/float64(len(order)), fmt.Sprintf("Wanted episodes · %d of %d series · %s", i+1, len(order), title))
		res, err := j.S.AutoSeries(ctx, id, bySeries[id])
		if err != nil {
			j.S.Log.Warn("missing search", "series_id", id, "err", err)
			continue
		}
		searched += len(bySeries[id])
		grabbed += len(res.Grabbed)
	}
	return searched, grabbed, nil
}

// upgradeSeries searches episodes whose files are below cutoff: across
// every series, the ones searched longest ago first, up to the batch, each
// marked searched. Taken series by series in title order, the batch went to
// the first series' episodes on every run, and when no indexer could
// improve them no other series was ever upgrade-searched (audit R1-9).
func (j *Jobs) upgradeSeries(ctx context.Context) (checked, grabbed int, err error) {
	all, err := j.S.DB.Q.ListAllSeries(ctx)
	if err != nil {
		return 0, 0, err
	}
	var below []upgradeEpisode
	for _, sr := range all {
		if sr.Monitored == 0 {
			continue
		}
		p, err := j.S.Profiles.Get(ctx, sr.ProfileID)
		if err != nil || !p.UpgradeAllowed {
			continue
		}
		eps, err := j.S.DB.Q.ListEpisodes(ctx, sr.ID)
		if err != nil {
			continue
		}
		for _, e := range eps {
			if e.Monitored == 0 || e.FileID == nil {
				continue
			}
			mf, err := j.S.DB.Q.GetMediaFile(ctx, *e.FileID)
			if err != nil {
				continue
			}
			if !decision.CutoffMet(p, &decision.ExistingFile{QualityID: int(mf.QualityID), CFScore: int(mf.CfScore)}) {
				below = append(below, upgradeEpisode{series: sr.ID, episode: e.ID, searched: e.LastSearchAt})
			}
		}
	}
	for _, batch := range pickUpgradeEpisodes(below, j.MissingBatch) {
		checked += len(batch.episodes)
		if res, err := j.S.AutoSeries(ctx, batch.series, batch.episodes); err == nil {
			grabbed += len(res.Grabbed)
		}
		now := j.S.Clock.Now().UnixMilli()
		for _, id := range batch.episodes {
			_ = j.S.DB.Q.SetEpisodeSearched(ctx, dbgen.SetEpisodeSearchedParams{ID: id, At: now})
		}
	}
	return checked, grabbed, nil
}

// upgradeEpisode is an episode below cutoff and when it was last searched.
type upgradeEpisode struct {
	series, episode, searched int64
}

// upgradeBatch is one series' episodes to upgrade-search together.
type upgradeBatch struct {
	series   int64
	episodes []int64
}

// pickUpgradeEpisodes takes up to budget episodes, the ones searched
// longest ago first (ties keep their order: series in title order, then
// season and episode), grouped by series in the order first taken.
func pickUpgradeEpisodes(below []upgradeEpisode, budget int) []upgradeBatch {
	sort.SliceStable(below, func(a, b int) bool { return below[a].searched < below[b].searched })
	if len(below) > budget {
		below = below[:max(budget, 0)]
	}
	var out []upgradeBatch
	at := map[int64]int{}
	for _, e := range below {
		i, ok := at[e.series]
		if !ok {
			i = len(out)
			at[e.series] = i
			out = append(out, upgradeBatch{series: e.series})
		}
		out[i].episodes = append(out[i].episodes, e.episode)
	}
	return out
}

// refreshAllSeries re-reads every series from TMDB.
func (j *Jobs) refreshAllSeries(ctx context.Context, r *jobs.Run, done, total int) (failed int, err error) {
	all, err := j.S.DB.Q.ListAllSeries(ctx)
	if err != nil {
		return 0, err
	}
	for i, sr := range all {
		if ctx.Err() != nil {
			return failed, ctx.Err()
		}
		if _, err := j.S.Series.Refresh(ctx, sr.ID); err != nil {
			failed++
			if errors.Is(err, tmdb.ErrNoKey) {
				return failed, jobs.Permanent(err)
			}
		}
		r.Progress(ctx, float64(done+i+1)/float64(max(total, 1)), fmt.Sprintf("%d of %d · %s", done+i+1, total, sr.Title))
	}
	return failed, nil
}

// scanSeries checks every episode file: missing ones are dropped (the
// episode becomes wanted) and video files nobody knows are counted.
func (j *Jobs) scanSeries(ctx context.Context, unreachable []string, gone *missingFiles, pace *system.Pacer) (checked, missing, unmapped int) {
	all, err := j.S.DB.Q.ListAllSeries(ctx)
	if err != nil {
		return 0, 0, 0
	}
	for _, sr := range all {
		files, err := j.S.DB.Q.ListSeriesFiles(ctx, sr.ID)
		if err != nil {
			continue
		}
		known := map[string]bool{}
		for _, mf := range files {
			checked++
			pace.Step(ctx)
			known[mf.Path] = true
			if _, serr := os.Stat(filepath.FromSlash(mf.Path)); errors.Is(serr, os.ErrNotExist) && !underUnreachable(mf.Path, unreachable) {
				if dropped, err := j.dropMissingEpisodeFile(ctx, sr, mf); err != nil {
					j.S.Log.Warn("forget a missing episode file", "series_id", sr.ID, "path", mf.Path, "err", err)
				} else if dropped {
					missing++
					gone.add(map[string]any{"kind": "file_missing", "seriesId": sr.ID, "title": sr.Title, "path": mf.Path})
				}
			}
		}
		_ = filepath.WalkDir(filepath.FromSlash(sr.Path), func(p string, de os.DirEntry, err error) error {
			if err != nil || de.IsDir() {
				return nil //nolint:nilerr // best effort
			}
			if isVideo(p) && !known[filepath.ToSlash(p)] {
				unmapped++
			}
			return nil
		})
	}
	return checked, missing, unmapped
}

func isVideo(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext != ".nfo" && parser.IsVideoExtension(ext)
}
