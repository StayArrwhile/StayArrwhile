package acquire

import (
	"context"
	"strconv"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
)

// A search grabbed only its best release, and when the grab refused that
// one release (a torrent that already failed here, one its indexer didn't
// hand over, one the client turned down), the search failed: the title got
// nothing, every search refused the same release again, and it waited for
// a person (item 157 D-1). Now the next accepted release is grabbed. The
// film, album and series searches, and RSS, which uses them, share this.

// grabBest grabs the release the engine recommends (decision.Best), or the
// next accepted one when the grab refuses that one release. ok is false
// when nothing was grabbed or refused; err is the first refusal when every
// release tried was refused, or any other failure (no client, a client that
// is down), which would fail them all.
//
// The delay profile is never got round (item 182.1): Evaluate holds only
// the best release, so while it is held (ds[0], PendingUntil) nothing worse
// is grabbed meanwhile, and it comes back as hold, for the caller to keep
// pending. A lower release reached after a refusal is checked with delayed
// (decision.PendingUntil) too: the first one held stops the search and is
// the hold.
func (s *Service) grabBest(title string, ds []decision.Decision, delayed func(decision.Decision) (time.Time, bool),
	grab func(decision.Decision) (dbgen.Download, error)) (dl dbgen.Download, ok bool, hold *decision.Decision, err error) {
	best := -1
	for i, d := range ds {
		if d.Recommended && d.Accepted() {
			best = i
			break
		}
	}
	if best < 0 {
		if len(ds) > 0 && ds[0].Recommended && !ds[0].PendingUntil.IsZero() {
			h := ds[0]
			return dbgen.Download{}, false, &h, nil
		}
		return dbgen.Download{}, false, nil, nil
	}
	var first error
	for i := best; i < len(ds); i++ {
		d := ds[i]
		if !d.Accepted() {
			continue
		}
		if i > best {
			if until, held := delayed(d); held {
				d.PendingUntil = until
				s.Log.Info("the next release is held by the delay profile; nothing grabbed until then", "title", title,
					"release", d.Candidate.Title, "until", until)
				return dbgen.Download{}, false, &d, nil
			}
		}
		dl, err := grab(d)
		if err == nil {
			return dl, true, nil, nil
		}
		if !downloads.ReleaseRefused(err) {
			return dbgen.Download{}, true, nil, err
		}
		s.Log.Info("release refused at the grab; trying the next", "title", title, "release", d.Candidate.Title, "err", err)
		if first == nil {
			first = err
		}
	}
	return dbgen.Download{}, first != nil, nil, first
}

// releaseKey tells releases apart: the same GUID on two indexers is two.
func releaseKey(d decision.Decision) string {
	return strconv.Itoa(d.Candidate.IndexerID) + "|" + d.Candidate.GUID
}

// grabSet grabs a series search's best set of releases (decision.BestSet).
// A release the grab refuses is left out and the set is picked again for
// the episodes it was to cover. held is the final pick's held releases.
func (s *Service) grabSet(ctx context.Context, sr dbgen.Series, ds []decision.Decision, res *SeriesAutoResult) (held []decision.Decision, err error) {
	refused := map[string]bool{}
	var first error
	for {
		pool := make([]decision.Decision, 0, len(ds))
		for _, d := range ds {
			if refused[releaseKey(d)] || covers(d, res.covered) {
				continue
			}
			pool = append(pool, d)
		}
		grab, hold := decision.BestSet(pool)
		again := false
		for _, d := range grab {
			if covers(d, res.covered) {
				continue // a release picked again this pass took these
			}
			dl, err := s.grabSeries(ctx, sr, d, false)
			if err != nil {
				if !downloads.ReleaseRefused(err) {
					return nil, err
				}
				s.Log.Info("release refused at the grab; picking again", "title", sr.Title, "release", d.Candidate.Title, "err", err)
				refused[releaseKey(d)], again = true, true
				if first == nil {
					first = err
				}
				continue
			}
			res.Grabbed = append(res.Grabbed, dl.Title)
			for _, id := range d.EpisodeIDs {
				res.covered[id] = true
			}
		}
		if !again {
			if len(res.Grabbed) == 0 && len(hold) == 0 && first != nil {
				return nil, first
			}
			return hold, nil
		}
	}
}

// covers says whether a release holds any of these episodes.
func covers(d decision.Decision, covered map[int64]bool) bool {
	for _, id := range d.EpisodeIDs {
		if covered[id] {
			return true
		}
	}
	return false
}
