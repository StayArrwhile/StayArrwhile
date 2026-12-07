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
// hand. The search first checks the file still doesn't fit, and the grab
// checks again: a downgrade only ever happens over a file that breaks its
// profile, and one a person keeps as it is is never replaced.

// ErrFits is a replace asked for over a file that fits its profile now.
var ErrFits = errors.New("this file fits its profile now, so there's nothing to replace")

// ErrKept is a replace asked for over a file a person keeps as it is.
var ErrKept = errors.New("you keep this file as it is, so it isn't replaced")

// ErrNotACopy is a release from a replace search that can't replace the
// file: it doesn't fit either, or something holds it back.
type ErrNotACopy struct{ Reason string }

func (e *ErrNotACopy) Error() string { return "this release can't replace the file: " + e.Reason }

// ReplaceOptions say how far a replace may go.
type ReplaceOptions struct {
	// Lower lets a copy one step down replace the file: the next resolution
	// under the file's its profile takes (decision.LowerFloor), never
	// further (a person said so, in words).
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
	// Resolution is the file's (for a series, the lowest of its files that
	// don't fit; 0: not known), and LowerTo how far a lower quality goes
	// (0: nowhere: the profile takes nothing lower, or the resolution isn't
	// known).
	Resolution int `json:"resolution"`
	LowerTo    int `json:"lowerTo"`
}

// replaceFloor is the replace mode's resolution floor over a file of res:
// its own, or with a lower quality allowed, one step down its profile.
func replaceFloor(p decision.Profile, res int, opts ReplaceOptions) (min, lowerTo int) {
	lowerTo = decision.LowerFloor(p, res)
	if opts.Lower && lowerTo > 0 {
		return lowerTo, lowerTo
	}
	return res, lowerTo
}

// filmReplace is the replace mode over a film's file, checked again now:
// ErrFits when it fits, ErrKept when a person keeps it as it is.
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
	if fit.Kept {
		return nil, ReplaceInfo{}, ErrKept
	}
	mf, err := s.DB.Q.GetMediaFile(ctx, *film.FileID)
	if err != nil {
		return nil, ReplaceInfo{}, fmt.Errorf("read the film's file: %w", err)
	}
	p, err := s.Profiles.Get(ctx, film.ProfileID)
	if err != nil {
		return nil, ReplaceInfo{}, fmt.Errorf("read the film's profile: %w", err)
	}
	q, _ := quality.ByID(int(mf.QualityID))
	r := &decision.Replace{}
	var lowerTo int
	r.MinResolution, lowerTo = replaceFloor(p, q.Resolution, opts)
	r.Lower = opts.Lower && lowerTo > 0
	return r, ReplaceInfo{FileID: mf.ID, Size: mf.Size, Quality: q.Name, Release: library.FileTitle(mf.SceneName, mf.Path), Fit: *fit,
		Lower: r.Lower, Resolution: q.Resolution, LowerTo: lowerTo}, nil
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
	s.keepReplace(replaceSlot{title: filmID, lower: opts.Lower}, ds, []int64{info.FileID})
	if results == nil {
		results = []indexers.Result{}
	}
	return ManualResult{FilmID: filmID, Decisions: ds, Indexers: results, SearchedAt: s.Clock.Now()}, info, nil
}

// GrabReplace grabs a copy from the film's last replace search under the
// lower choice the copy was picked with (opts, as that search was asked).
// It must be one that search took as a copy that fits, and the file must be
// the one it judged and still not fit, under the same choice (the dialog
// may have stood open while the profile changed, or a file come in).
func (s *Service) GrabReplace(ctx context.Context, filmID int64, guid string, indexerID int, opts ReplaceOptions) (dbgen.Download, error) {
	d, key, err := s.cachedReplace(replaceSlot{title: filmID, lower: opts.Lower}, guid, indexerID)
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
	r, info, err := s.filmReplace(ctx, film, opts)
	if err != nil {
		return dbgen.Download{}, err
	}
	if len(key.fileIDs) != 1 || key.fileIDs[0] != info.FileID {
		return dbgen.Download{}, &ErrNotACopy{Reason: "the film's file changed since the search: search again"}
	}
	if floor := r.Floor(nil); floor > 0 && d.Quality.Resolution < floor {
		return dbgen.Download{}, &ErrNotACopy{Reason: fmt.Sprintf("it is lower than %dp, as low as a copy over this file goes", floor)}
	}
	return s.Downloads.Grab(ctx, downloads.GrabRequest{ItemKind: "film", ItemID: filmID, ItemName: film.Title, Decision: d, Manual: true})
}

// replaceKey is what a replace search judged: the files (a film's; a
// series' that don't fit). Its grab holds to them.
type replaceKey struct {
	fileIDs []int64
}

// replaceSlot is where a replace search is kept for its grab: one for each
// title (a film's id, or a series' seriesCacheKey), what of a series it
// searched (ReplaceScope) and lower choice. The dialog can have a search
// with "Allow one step down" off and one with it on running at once, and
// a search left running in one episode's dialog can end after the next
// episode's: with one slot a title, the grab read whichever ended last,
// and refused the copy the person was shown.
type replaceSlot struct {
	title int64
	scope ReplaceScope
	lower bool
}

// replaceKept is how long a replace search is kept for its grab.
const replaceKept = 30 * time.Minute

// keepReplace keeps a replace search's verdicts in its slot, for its grab,
// and lets go of those too old to grab from.
func (s *Service) keepReplace(slot replaceSlot, ds []decision.Decision, fileIDs []int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rcache == nil {
		s.rcache = map[replaceSlot]cached{}
	}
	now := s.Clock.Now()
	for k, c := range s.rcache {
		if now.Sub(c.at) > replaceKept {
			delete(s.rcache, k)
		}
	}
	s.rcache[slot] = cached{at: now, decisions: ds, replace: &replaceKey{fileIDs: fileIDs}}
}

// cachedReplace finds a release in a replace search's results (in its
// slot) and checks it is a copy that fits.
func (s *Service) cachedReplace(slot replaceSlot, guid string, indexerID int) (decision.Decision, replaceKey, error) {
	s.mu.Lock()
	c, ok := s.rcache[slot]
	s.mu.Unlock()
	if !ok || s.Clock.Now().Sub(c.at) > replaceKept || c.replace == nil {
		return decision.Decision{}, replaceKey{}, ErrNotCached
	}
	rk := *c.replace
	for _, d := range c.decisions {
		if d.Candidate.GUID != guid || (indexerID != 0 && d.Candidate.IndexerID != indexerID) {
			continue
		}
		if !d.Replace || !d.Accepted() {
			why := "it isn't a copy of this title"
			if len(d.Rejections) > 0 {
				why = d.Rejections[0].Message
			}
			return d, rk, &ErrNotACopy{Reason: why}
		}
		return d, rk, nil
	}
	return decision.Decision{}, rk, ErrNotCached
}
