package acquire

import (
	"context"
	"fmt"
	"slices"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Replacing episode files that don't fit (replace.go has the films'). A
// release replaces only whole files that don't fit: an E03-E04 file goes
// only with a release covering both, and never an episode whose file fits
// (decision.Replace.Covers). A season pack does, when its episodes' files
// are all ones that don't fit (or missing). A file a person keeps as it is
// counts as one that fits, and nothing replaces it: the upgrade rule takes
// nothing over it either (decision.ExistingFile.Kept).

// seriesReplace is the replace mode over a series' episode files that don't
// fit, checked again now. Each file has its own floor (its resolution, or
// one step down), and a release is held to the highest among the files it
// replaces. The info is for the dialog: one episode's own file
// (episodeID), else the highest-resolution file. ErrKept: the episode asked
// about has a file a person keeps, or every file that doesn't fit is kept.
// ErrFits: none left.
func (s *Service) seriesReplace(ctx context.Context, sr dbgen.Series, episodeID int64, opts ReplaceOptions) (*decision.Replace, ReplaceInfo, error) {
	if _, err := s.Profiles.CheckTitle(ctx, "series", sr.ID); err != nil {
		return nil, ReplaceInfo{}, err
	}
	fits, err := s.Profiles.SeriesFits(ctx, sr.ID)
	if err != nil {
		return nil, ReplaceInfo{}, err
	}
	if f, bad := fits[episodeID]; bad && f.Kept {
		return nil, ReplaceInfo{}, ErrKept
	}
	eps, err := s.DB.Q.ListEpisodes(ctx, sr.ID)
	if err != nil {
		return nil, ReplaceInfo{}, err
	}
	r := &decision.Replace{Episodes: map[int64]int64{}, FileEpisodes: map[int64][]int64{}, Fitting: map[int64]bool{}, FileFloor: map[int64]int{}}
	res := map[int64]int{}
	kept := false
	for _, e := range eps {
		if e.FileID == nil {
			continue
		}
		if f, bad := fits[e.ID]; !bad || f.Kept {
			r.Fitting[e.ID] = true
			kept = kept || bad
			continue
		}
		r.Episodes[e.ID] = *e.FileID
		if len(r.FileEpisodes[*e.FileID]) == 0 {
			if mf, err := s.DB.Q.GetMediaFile(ctx, *e.FileID); err == nil {
				q, _ := quality.ByID(int(mf.QualityID))
				res[*e.FileID] = q.Resolution
			}
		}
		r.FileEpisodes[*e.FileID] = append(r.FileEpisodes[*e.FileID], e.ID)
	}
	if len(r.Episodes) == 0 && kept {
		return nil, ReplaceInfo{}, ErrKept
	}
	if len(r.Episodes) == 0 {
		return nil, ReplaceInfo{}, ErrFits
	}
	p, err := s.Profiles.Get(ctx, sr.ProfileID)
	if err != nil {
		return nil, ReplaceInfo{}, fmt.Errorf("read the series' profile: %w", err)
	}
	for id, rs := range res {
		r.FileFloor[id], _ = replaceFloor(p, rs, opts)
	}
	shown := 0 // the dialog's file: the episode's own, else the highest
	if f, ok := r.Episodes[episodeID]; ok {
		shown = res[f]
	} else {
		for _, rs := range res {
			shown = max(shown, rs)
		}
	}
	_, lowerTo := replaceFloor(p, shown, opts)
	r.Lower = opts.Lower && lowerTo > 0
	return r, ReplaceInfo{Lower: r.Lower, Resolution: shown, LowerTo: lowerTo}, nil
}

// fileIDs are the files a series replace works over, sorted.
func fileIDs(r *decision.Replace) []int64 {
	out := make([]int64, 0, len(r.FileEpisodes))
	for id := range r.FileEpisodes {
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// ReplaceScope is what of a series a replace search was for: one episode,
// or a season (EpisodeID 0). Each is kept apart, and a grab names the one
// its copy was picked from.
type ReplaceScope struct {
	EpisodeID int64
	Season    int
}

// ManualSeriesReplace is ManualSeries over the series' episode files that
// don't fit: every candidate for one episode or a season, judged as copies
// to replace them (the series page's Replace dialog).
func (s *Service) ManualSeriesReplace(ctx context.Context, seriesID int64, season int, episodeID int64, opts ReplaceOptions) (SeriesManualResult, ReplaceInfo, error) {
	scope := ReplaceScope{EpisodeID: episodeID}
	if episodeID == 0 {
		scope.Season = season
	}
	sr, err := s.Series.Get(ctx, seriesID)
	if err != nil {
		return SeriesManualResult{}, ReplaceInfo{}, err
	}
	r, info, err := s.seriesReplace(ctx, sr, episodeID, opts)
	if err != nil {
		return SeriesManualResult{}, info, err
	}
	req := seriesRequest{search: "manual", requested: map[int64]bool{}, replace: r}
	var q indexers.SeriesQuery
	label := fmt.Sprintf("Season %d", season)
	if episodeID != 0 {
		ep, err := s.DB.Q.GetEpisode(ctx, episodeID)
		if err != nil || ep.SeriesID != seriesID {
			return SeriesManualResult{}, info, library.ErrNotFound
		}
		req.requested[ep.ID] = true
		season = int(ep.SeasonNumber)
		q = s.SeriesQueryFor(ctx, sr, season, &ep)
		label = decision.EpisodeLabel(season, nil, []int{int(ep.EpisodeNumber)}, false)
	} else {
		req.season = true
		eps, _ := s.DB.Q.ListEpisodes(ctx, seriesID)
		for _, e := range eps {
			if e.SeasonNumber == int64(season) {
				req.requested[e.ID] = true
			}
		}
		q = s.SeriesQueryFor(ctx, sr, season, nil)
	}
	cands, results, err := s.Indexers.SearchSeries(ctx, q)
	if err != nil {
		return SeriesManualResult{}, info, err
	}
	ds, err := s.evaluateSeries(ctx, sr, cands, req)
	if err != nil {
		return SeriesManualResult{}, info, err
	}
	s.keepReplace(replaceSlot{title: seriesCacheKey(seriesID), scope: scope, lower: opts.Lower}, ds, fileIDs(r))
	if results == nil {
		results = []indexers.Result{}
	}
	return SeriesManualResult{SeriesID: seriesID, Season: season, EpisodeID: episodeID, Label: label, Decisions: ds,
		Indexers: results, SearchedAt: s.Clock.Now()}, info, nil
}

// GrabSeriesReplace grabs a copy from the series' last replace search for
// the episode or season (scope) and lower choice (opts) the copy was picked
// from, once its episodes' files are checked again under that choice: it
// must still replace only whole files that don't fit, and ones the search
// judged.
func (s *Service) GrabSeriesReplace(ctx context.Context, seriesID int64, guid string, indexerID int, opts ReplaceOptions, scope ReplaceScope) (dbgen.Download, error) {
	d, key, err := s.cachedReplace(replaceSlot{title: seriesCacheKey(seriesID), scope: scope, lower: opts.Lower}, guid, indexerID)
	if err != nil {
		return dbgen.Download{}, err
	}
	sr, err := s.Series.Get(ctx, seriesID)
	if err != nil {
		return dbgen.Download{}, err
	}
	unlock, err := s.turn(ctx, "series", seriesID)
	if err != nil {
		return dbgen.Download{}, err
	}
	defer unlock()
	r, _, err := s.seriesReplace(ctx, sr, 0, opts)
	if err != nil {
		return dbgen.Download{}, err
	}
	if !r.Covers(d.EpisodeIDs) {
		return dbgen.Download{}, &ErrNotACopy{Reason: "its episodes' files fit now, or it covers only part of a file that doesn't"}
	}
	if floor := r.Floor(d.EpisodeIDs); floor > 0 && d.Quality.Resolution < floor {
		return dbgen.Download{}, &ErrNotACopy{Reason: fmt.Sprintf("it is lower than %dp, as low as a copy over those files goes", floor)}
	}
	for _, e := range d.EpisodeIDs {
		if f, ok := r.Episodes[e]; ok && !slices.Contains(key.fileIDs, f) {
			return dbgen.Download{}, &ErrNotACopy{Reason: "the series' files changed since the search: search again"}
		}
	}
	return s.grabSeries(ctx, sr, d, true)
}
