package acquire

import (
	"context"
	"errors"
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
// are all ones that don't fit (or missing).

// seriesReplace is the replace mode over a series' episode files that don't
// fit, checked again now. only limits it to those files (nil: every file
// of the series that doesn't fit); the others count as fitting, so a
// release over them is judged by the upgrade rule. ErrFits: none left.
func (s *Service) seriesReplace(ctx context.Context, seriesID int64, only []int64, opts ReplaceOptions) (*decision.Replace, error) {
	if _, err := s.Profiles.CheckTitle(ctx, "series", seriesID); err != nil {
		return nil, err
	}
	fits, err := s.Profiles.SeriesFits(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	eps, err := s.DB.Q.ListEpisodes(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	r := &decision.Replace{Episodes: map[int64]int64{}, FileEpisodes: map[int64][]int64{}, Fitting: map[int64]bool{}}
	lowest := 0
	for _, e := range eps {
		if e.FileID == nil {
			continue
		}
		if _, bad := fits[e.ID]; !bad || (only != nil && !slices.Contains(only, *e.FileID)) {
			r.Fitting[e.ID] = true
			continue
		}
		r.Episodes[e.ID] = *e.FileID
		if len(r.FileEpisodes[*e.FileID]) == 0 {
			if mf, err := s.DB.Q.GetMediaFile(ctx, *e.FileID); err == nil {
				if q, _ := quality.ByID(int(mf.QualityID)); lowest == 0 || q.Resolution < lowest {
					lowest = q.Resolution
				}
			}
		}
		r.FileEpisodes[*e.FileID] = append(r.FileEpisodes[*e.FileID], e.ID)
	}
	if len(r.Episodes) == 0 {
		return nil, ErrFits
	}
	if !opts.Lower {
		r.MinResolution = lowest
	}
	return r, nil
}

// ManualSeriesReplace is ManualSeries over the series' episode files that
// don't fit: every candidate for one episode or a season, judged as copies
// to replace them (the series page's Replace dialog).
func (s *Service) ManualSeriesReplace(ctx context.Context, seriesID int64, season int, episodeID int64, opts ReplaceOptions) (SeriesManualResult, error) {
	sr, err := s.Series.Get(ctx, seriesID)
	if err != nil {
		return SeriesManualResult{}, err
	}
	r, err := s.seriesReplace(ctx, seriesID, nil, opts)
	if err != nil {
		return SeriesManualResult{}, err
	}
	req := seriesRequest{search: "manual", requested: map[int64]bool{}, replace: r}
	var q indexers.SeriesQuery
	label := fmt.Sprintf("Season %d", season)
	if episodeID != 0 {
		ep, err := s.DB.Q.GetEpisode(ctx, episodeID)
		if err != nil || ep.SeriesID != seriesID {
			return SeriesManualResult{}, library.ErrNotFound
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
		return SeriesManualResult{}, err
	}
	ds, err := s.evaluateSeries(ctx, sr, cands, req)
	if err != nil {
		return SeriesManualResult{}, err
	}
	s.mu.Lock()
	if s.rcache == nil {
		s.rcache = map[int64]cached{}
	}
	s.rcache[seriesCacheKey(seriesID)] = cached{at: s.Clock.Now(), decisions: ds}
	s.mu.Unlock()
	if results == nil {
		results = []indexers.Result{}
	}
	return SeriesManualResult{SeriesID: seriesID, Season: season, EpisodeID: episodeID, Label: label, Decisions: ds,
		Indexers: results, SearchedAt: s.Clock.Now()}, nil
}

// GrabSeriesReplace grabs a copy from the series' last replace search, once
// its episodes' files are checked again: it must still replace only whole
// files that don't fit.
func (s *Service) GrabSeriesReplace(ctx context.Context, seriesID int64, guid string, indexerID int) (dbgen.Download, error) {
	d, err := s.cachedReplace(seriesCacheKey(seriesID), guid, indexerID)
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
	r, err := s.seriesReplace(ctx, seriesID, nil, ReplaceOptions{Lower: true})
	if err != nil {
		return dbgen.Download{}, err
	}
	if !r.Covers(d.EpisodeIDs) {
		return dbgen.Download{}, &ErrNotACopy{Reason: "its episodes' files fit now, or it covers only part of a file that doesn't"}
	}
	return s.grabSeries(ctx, sr, d, true)
}

// AutoReplaceEpisodes searches for copies that fit over one episode file of
// a series (the replace job) and grabs the best: a release for its
// episodes, or a season pack whose files all don't fit. A series with a
// download on its way is left for later; nothing found is said on the
// file only when it is final.
func (s *Service) AutoReplaceEpisodes(ctx context.Context, seriesID, fileID int64, opts ReplaceOptions) (ReplaceResult, error) {
	var res ReplaceResult
	sr, err := s.Series.Get(ctx, seriesID)
	if err != nil {
		return res, err
	}
	if busy, err := s.seriesBusy(ctx, seriesID); err != nil || busy {
		res.Note = "a download for it is on its way"
		return res, err
	}
	r, err := s.seriesReplace(ctx, seriesID, []int64{fileID}, opts)
	if err != nil {
		return res, err
	}
	eps, err := s.DB.Q.ListEpisodesByFile(ctx, &fileID)
	if err != nil || len(eps) == 0 {
		return res, ErrFits
	}
	req := seriesRequest{search: "auto", requested: map[int64]bool{}, replace: r}
	var cands []decision.Candidate
	var results []indexers.Result
	for _, e := range eps {
		req.requested[e.ID] = true
		c, rs, err := s.Indexers.SearchSeries(ctx, s.SeriesQueryFor(ctx, sr, int(e.SeasonNumber), &e))
		if err != nil {
			return res, err
		}
		cands, results = append(cands, c...), append(results, rs...)
	}
	res.Found = len(cands)
	unlock, err := s.turnWithin(ctx, "series", seriesID, s.turnWait())
	if errors.Is(err, ErrBusy) {
		res.Note = busyReason
		return res, nil
	} else if err != nil {
		return res, err
	}
	defer unlock()
	ds, err := s.evaluateSeries(ctx, sr, cands, req)
	if err != nil {
		return res, err
	}
	got := SeriesAutoResult{covered: map[int64]bool{}}
	if _, err := s.grabSet(ctx, sr, ds, &got); err != nil {
		return res, err
	}
	if len(got.Grabbed) > 0 {
		res.Grabbed = got.Grabbed[0]
		return res, s.Profiles.Searched(ctx, fileID, "")
	}
	res.Note, res.Final = nothingNote(ds, results)
	if res.Final {
		return res, s.Profiles.Searched(ctx, fileID, res.Note)
	}
	return res, nil
}

// seriesBusy reports whether a download for the series is on its way.
func (s *Service) seriesBusy(ctx context.Context, seriesID int64) (bool, error) {
	active, err := s.DB.Q.ListActiveDownloads(ctx)
	if err != nil {
		return false, err
	}
	for _, d := range active {
		if d.ItemKind == "series" && d.ItemID == seriesID {
			return true, nil
		}
	}
	return false, nil
}
