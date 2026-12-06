package acquire

import (
	"context"
	"errors"
	"fmt"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Replacing a file that doesn't fit its profile with a copy that does
// (decision.Replace): the title page's dialog searches and grabs one by
// hand; the replace job (fitjobs.go) does it for the files a card or Select
// mode asked for. Each first checks the file still doesn't fit, and the
// grab checks again: a downgrade only ever happens over a file that breaks
// its profile.

// ErrFits is a replace asked for over a file that fits its profile now.
var ErrFits = errors.New("this file fits its profile now, so there's nothing to replace")

// ErrNotACopy is a release from a replace search that can't replace the
// file: it doesn't fit either, or something holds it back.
type ErrNotACopy struct{ Reason string }

func (e *ErrNotACopy) Error() string { return "this release can't replace the file: " + e.Reason }

// ReplaceOptions say how far a replace may go.
type ReplaceOptions struct {
	// Lower lets a copy of a lower resolution than the file's replace it
	// (a person said so, in words).
	Lower bool
}

// ReplaceInfo is the file a replace search works over.
type ReplaceInfo struct {
	FileID  int64           `json:"fileId"`
	Size    int64           `json:"size"`
	Quality string          `json:"quality"`
	Release string          `json:"release"`
	Fit     library.FileFit `json:"fit"`
	Lower   bool            `json:"lower"`
}

// filmReplace is the replace mode over a film's file, checked again now:
// ErrFits when it fits.
func (s *Service) filmReplace(ctx context.Context, film dbgen.Film, opts ReplaceOptions) (*decision.Replace, ReplaceInfo, error) {
	if film.FileID == nil {
		return nil, ReplaceInfo{}, ErrFits
	}
	if _, err := s.Profiles.CheckFiles(ctx, *film.FileID, nil); err != nil {
		return nil, ReplaceInfo{}, err
	}
	fit, err := s.Profiles.FileFit(ctx, *film.FileID)
	if err != nil {
		return nil, ReplaceInfo{}, err
	}
	if fit == nil {
		return nil, ReplaceInfo{}, ErrFits
	}
	mf, err := s.DB.Q.GetMediaFile(ctx, *film.FileID)
	if err != nil {
		return nil, ReplaceInfo{}, fmt.Errorf("read the film's file: %w", err)
	}
	q, _ := quality.ByID(int(mf.QualityID))
	r := &decision.Replace{}
	if !opts.Lower {
		r.MinResolution = q.Resolution
	}
	return r, ReplaceInfo{FileID: mf.ID, Size: mf.Size, Quality: q.Name, Release: library.FileTitle(mf.SceneName, mf.Path), Fit: *fit, Lower: opts.Lower}, nil
}

// ManualReplace searches every indexer for a copy that fits, over a film's
// file that doesn't, and returns every candidate with its verdict (the
// title page's Replace dialog). Its releases are kept apart from the
// ordinary search's, for GrabReplace.
func (s *Service) ManualReplace(ctx context.Context, filmID int64, opts ReplaceOptions) (ManualResult, ReplaceInfo, error) {
	film, err := s.Films.Get(ctx, filmID)
	if err != nil {
		return ManualResult{}, ReplaceInfo{}, err
	}
	r, info, err := s.filmReplace(ctx, film, opts)
	if err != nil {
		return ManualResult{}, info, err
	}
	item, err := s.Films.Item(ctx, film)
	if err != nil {
		return ManualResult{}, info, err
	}
	cands, results, err := s.Indexers.SearchFilm(ctx, s.filmQuery(film, item))
	if err != nil {
		return ManualResult{}, info, err
	}
	dctx, err := s.context(ctx, film, "manual")
	if err != nil {
		return ManualResult{}, info, err
	}
	dctx.Replace = r
	ds := decision.Evaluate(dctx, item, dedupe(cands))
	s.mu.Lock()
	if s.rcache == nil {
		s.rcache = map[int64]cached{}
	}
	s.rcache[filmID] = cached{at: s.Clock.Now(), decisions: ds}
	s.mu.Unlock()
	if results == nil {
		results = []indexers.Result{}
	}
	return ManualResult{FilmID: filmID, Decisions: ds, Indexers: results, SearchedAt: s.Clock.Now()}, info, nil
}

// GrabReplace grabs a copy from the film's last replace search. It must be
// one the search took as a copy that fits, and the file must still not
// fit (the dialog may have stood open while the profile changed).
func (s *Service) GrabReplace(ctx context.Context, filmID int64, guid string, indexerID int) (dbgen.Download, error) {
	d, err := s.cachedReplace(filmID, guid, indexerID)
	if err != nil {
		return dbgen.Download{}, err
	}
	film, err := s.Films.Get(ctx, filmID)
	if err != nil {
		return dbgen.Download{}, err
	}
	unlock, err := s.turn(ctx, "film", filmID)
	if err != nil {
		return dbgen.Download{}, err
	}
	defer unlock()
	if _, _, err := s.filmReplace(ctx, film, ReplaceOptions{Lower: true}); err != nil {
		return dbgen.Download{}, err
	}
	return s.Downloads.Grab(ctx, downloads.GrabRequest{ItemKind: "film", ItemID: filmID, ItemName: film.Title, Decision: d, Manual: true})
}

// cachedReplace finds a release in a replace search's results (by the
// cache key: a film's id, or a series' seriesCacheKey) and checks it is a
// copy that fits.
func (s *Service) cachedReplace(key int64, guid string, indexerID int) (decision.Decision, error) {
	s.mu.Lock()
	c, ok := s.rcache[key]
	s.mu.Unlock()
	if !ok || s.Clock.Now().Sub(c.at) > 30*time.Minute {
		return decision.Decision{}, ErrNotCached
	}
	for _, d := range c.decisions {
		if d.Candidate.GUID != guid || (indexerID != 0 && d.Candidate.IndexerID != indexerID) {
			continue
		}
		if !d.Replace || !d.Accepted() {
			why := "it isn't a copy of this title"
			if len(d.Rejections) > 0 {
				why = d.Rejections[0].Message
			}
			return d, &ErrNotACopy{Reason: why}
		}
		return d, nil
	}
	return decision.Decision{}, ErrNotCached
}

// ReplaceResult says what a replace search for a file did.
type ReplaceResult struct {
	Found   int    `json:"found"`
	Grabbed string `json:"grabbed,omitempty"`
	// Note says why nothing was taken.
	Note string `json:"note,omitempty"`
	// Final: the note holds for now (every indexer answered and the closest
	// releases were turned down for good), so the file waits FitRetryDays.
	Final bool `json:"final,omitempty"`
}

// AutoReplace searches for a copy that fits over a film's file and grabs
// the best (the replace job). A film with a download on its way is left
// for later; nothing found is said on the file only when it is final.
func (s *Service) AutoReplace(ctx context.Context, filmID int64, opts ReplaceOptions) (ReplaceResult, error) {
	var res ReplaceResult
	film, err := s.Films.Get(ctx, filmID)
	if err != nil {
		return res, err
	}
	if _, err := s.DB.Q.ActiveDownloadForItem(ctx, dbgen.ActiveDownloadForItemParams{ItemKind: "film", ItemID: filmID}); err == nil {
		res.Note = "a download for it is on its way"
		return res, nil
	}
	r, info, err := s.filmReplace(ctx, film, opts)
	if err != nil {
		return res, err
	}
	item, err := s.Films.Item(ctx, film)
	if err != nil {
		return res, err
	}
	cands, results, err := s.Indexers.SearchFilm(ctx, s.filmQuery(film, item))
	if err != nil {
		return res, err
	}
	cands = dedupe(cands)
	res.Found = len(cands)
	unlock, err := s.turn(ctx, "film", filmID)
	if errors.Is(err, ErrBusy) {
		res.Note = busyReason
		return res, nil
	} else if err != nil {
		return res, err
	}
	defer unlock()
	dctx, err := s.context(ctx, film, "auto")
	if err != nil {
		return res, err
	}
	dctx.Replace = r
	ds := decision.Evaluate(dctx, item, cands)
	if best, ok := decision.Best(ds); ok {
		dl, err := s.Downloads.Grab(ctx, downloads.GrabRequest{ItemKind: "film", ItemID: filmID, ItemName: film.Title, Decision: best})
		if err != nil {
			return res, err
		}
		res.Grabbed = dl.Title
		return res, s.Profiles.Searched(ctx, info.FileID, "")
	}
	res.Note, res.Final = nothingNote(ds, results)
	if res.Final {
		return res, s.Profiles.Searched(ctx, info.FileID, res.Note)
	}
	return res, nil
}

// nothingNote says why a replace search took nothing, and whether that is
// final: every indexer answered and the closest releases were turned down
// for good.
func nothingNote(ds []decision.Decision, results []indexers.Result) (string, bool) {
	searched, total, _, _ := indexers.Coverage(results)
	note := decision.SearchNote(ds)
	if note == "" {
		note = "nothing found"
	}
	if cov := indexers.CoverageNote(results); cov != "" {
		note += " · " + cov
	}
	return note, total > 0 && searched == total && decision.NothingFits(ds)
}
