package acquire

import (
	"context"
	"encoding/json"
	"slices"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// RealSize is a grab judged again at the size its download client reports.
// A grab is judged on the size the indexer gives, and an indexer page can
// give the wrong one (1337x's "21.4 GB" read as 21 bytes): a 44 GB release
// the profile turns down was grabbed as a 44-byte one, and nothing looked
// at its size again until it had replaced a good file.
type RealSize struct {
	// Misfits are the ways the release breaks its profile at its real size
	// that weren't known, or accepted, at the size it was grabbed on, as the
	// fit check says them (decision.CheckFit). None: the real size changes
	// nothing.
	Misfits []decision.Misfit
	// Release is the grab's decision with the real size, and the formats
	// and score the engine gives it at that size.
	Release decision.Decision
	// Was is the size the release was grabbed on.
	Was int64
	// Profile names the profile it was judged by.
	Profile string
	// Note, when set, says why the autopilot asks rather than acts.
	Note string
	// Fits says the release fits its profile at the real size: every misfit
	// there is one the owner took.
	Fits bool
	// TakenByHand says the owner chose the release: grabbed it by hand (over
	// a refusal or not) or kept it downloading. It is read from the stored
	// release's marker (downloads.Release.OwnerChose), which nothing clears,
	// and from refusals taken by hand on releases grabbed before the marker.
	// The autopilot never removes one of those by itself.
	TakenByHand bool
}

// judged is what judging a download's release again needs: the release as
// grabbed, the engine's context and the item it was grabbed for.
type judged struct {
	grabbed decision.Decision
	dctx    *decision.Context
	item    decision.Item
}

// judging loads what judging download d's release again needs. ok is false
// when there is nothing to judge: no grab record, music, or a title no
// longer in the library.
func (s *Service) judging(ctx context.Context, d dbgen.Download) (j judged, ok bool, err error) {
	if err := json.Unmarshal([]byte(d.ReleaseJson), &j.grabbed); err != nil || j.grabbed.Candidate.Title == "" {
		return judged{}, false, nil
	}
	switch d.ItemKind {
	case "film":
		film, err := s.Films.Get(ctx, d.ItemID)
		if err != nil {
			return judged{}, false, nil
		}
		if j.item, err = s.Films.Item(ctx, film); err != nil {
			return judged{}, false, err
		}
		if j.dctx, err = s.Profiles.ItemContext(ctx, film.ProfileID, "film", film.ID, "auto"); err != nil {
			return judged{}, false, err
		}
	case "series":
		if s.Series == nil {
			return judged{}, false, nil
		}
		sr, err := s.Series.Get(ctx, d.ItemID)
		if err != nil {
			return judged{}, false, nil
		}
		st, err := s.seriesState(ctx, sr)
		if err != nil {
			return judged{}, false, err
		}
		if j.item, err = s.seriesItem(ctx, st, library.ParseFor(j.grabbed.Candidate.Title), seriesRequest{}); err != nil {
			return judged{}, false, err
		}
		if j.dctx, err = s.Profiles.SeriesContext(ctx, sr.ProfileID, sr.ID, "auto"); err != nil {
			return judged{}, false, err
		}
	default:
		return judged{}, false, nil
	}
	// Judged as at the grab, without asking TMDB about a name with no year
	// again: only the size has changed.
	j.item.OtherFilms = nil
	return j, true, nil
}

// AtRealSize judges download d's release again at size, its real size, as
// the fit check judges a file: films whole, a series' release per episode
// (its size divided among the episodes it holds, each held to one
// episode's runtime), so a season pack is judged as the episode files it
// will be imported as. ok is false when there is nothing to judge.
func (s *Service) AtRealSize(ctx context.Context, d dbgen.Download, size int64) (rs RealSize, ok bool, err error) {
	j, ok, err := s.judging(ctx, d)
	if !ok || err != nil || size <= 0 {
		return RealSize{}, false, err
	}
	rs = RealSize{Was: j.grabbed.Candidate.Size, Profile: j.dctx.Profile.Name,
		TakenByHand: downloads.ReleaseOf(d).OwnerChose || len(j.grabbed.Rejections) > 0}
	rs.Misfits, rs.Release, rs.Fits = judge(j.dctx, j.item, j.grabbed, size)
	return rs, true, nil
}

// judge is the size check's verdict on a release, grabbed as grabbed (as
// the download keeps it), at its real size: the misfits the real size
// brings, the release to keep with the download from now on (the real
// size, and the score, formats and refusals taken at it), and whether the
// release fits at that size (every misfit one the owner took).
func judge(dctx *decision.Context, item decision.Item, grabbed decision.Decision, size int64) (misfits []decision.Misfit, release decision.Decision, fits bool) {
	// The profile as it is today, at the size grabbed on and at the real one.
	c := grabbed.Candidate
	c.Size = size
	atGrab := decision.CheckFit(dctx, perEpisode(item), facts(grabbed, item, grabbed.Candidate.Size))
	atReal := decision.CheckFit(dctx, perEpisode(item), facts(grabbed, item, size))
	// Scores are taken as the fit check takes them: at the kindest size
	// within its margin, so the two can't disagree about a size format that
	// one rounding of the size meets and another doesn't. The score kept
	// with the download (then with its file: the queue, the cutoff and the
	// import's upgrade check go by it) is that one too: kept at the exact
	// size, a download that fits missed its cutoff, and the release it came
	// from was grabbed again as an upgrade over it.
	then, kind := kindest(dctx, item, grabbed.Candidate), kindest(dctx, item, c)
	misfits = newMisfits(grabbed, then, atGrab, atReal, size, kind.Score, kind.Formats)
	release = grabbed
	release.Candidate, release.Formats, release.Score = c, kind.Formats, kind.Score
	release.Rejections = stillTaken(grabbed, size, kind.Score, kind.Formats)
	fits = true
	for _, m := range atReal {
		fits = fits && release.Has(m.Code)
	}
	return misfits, release, fits
}

// kindest is the engine's decision on a candidate at the size within
// decision.FitMargin of its own that scores best, as the fit check scores a
// file.
func kindest(dctx *decision.Context, item decision.Item, c decision.Candidate) decision.Decision {
	best := decision.Score(dctx, item, c)
	if c.Size <= 0 {
		return best
	}
	for _, n := range []int64{int64(float64(c.Size) / (1 + decision.FitMargin)), int64(float64(c.Size) * (1 + decision.FitMargin))} {
		o := c
		o.Size = n
		if d := decision.Score(dctx, item, o); d.Score > best.Score {
			best = d
		}
	}
	return best
}

// stillTaken are the refusals the owner took the release with (grabbed as
// the download keeps it: the size, score and formats they took it at) that
// still hold at the real size, score and formats. Kept with the real size,
// a refusal taken at a smaller size, a better score or fewer formats scored
// down would cover what the owner never saw: a grab by hand over a 50 GB
// size refusal that is 60 GB, or over a "-100 for x264" format that now
// matches a format added since at -10000. Those go, so the import asks.
func stillTaken(grabbed decision.Decision, size int64, score int, formats []decision.FormatMatch) []decision.Rejection {
	out := make([]decision.Rejection, 0, len(grabbed.Rejections))
	for _, r := range grabbed.Rejections {
		if decision.OwnerAccepted(grabbed, decision.Misfit{Code: r.Code}, size, score, formats) {
			out = append(out, r)
		}
	}
	return out
}

// KeepAtRealSize is the owner's "Keep downloading" on the size check's card:
// download d's release as stored (at its real size, by AtRealSize) with
// each way it breaks its profile at that size recorded as a refusal the
// owner took it with ("Kept by you at its real size: …"), as a grab by hand
// over a refusal records it. Neither this check nor the import asks about
// those again (decision.OwnerAccepted), unless the size or score turns out
// worse than what was kept.
func (s *Service) KeepAtRealSize(ctx context.Context, d dbgen.Download) (decision.Decision, bool, error) {
	j, ok, err := s.judging(ctx, d)
	if !ok || err != nil {
		return decision.Decision{}, false, err
	}
	kept := j.grabbed
	kept.Rejections = slices.Clone(kept.Rejections)
	for _, m := range decision.CheckFit(j.dctx, perEpisode(j.item), facts(j.grabbed, j.item, kept.Candidate.Size)) {
		if !kept.Has(m.Code) {
			kept.Rejections = append(kept.Rejections, decision.Rejection{Code: m.Code, Message: "Kept by you at its real size: " + m.Text, Permanent: true})
		}
	}
	return kept, true, nil
}

// perEpisode is the item a series' release is judged against per episode:
// one episode, with one episode's runtime (and the reasons say "1 episode
// (52 min)", not "6 episodes (52 min)").
func perEpisode(item decision.Item) decision.Item {
	if n := len(item.EpisodeIDs); item.IsEpisode() && n > 1 {
		item.RuntimeMin /= n
		item.EpisodeIDs = item.EpisodeIDs[:1]
		if len(item.Episodes) > 1 {
			item.Episodes = item.Episodes[:1]
		}
	}
	return item
}

// facts is a release of size as the fit check reads it, with its indexer
// flags as the engine and the import guard score it: a series' release as
// one of its episode files (its size divided among them). It is judged as
// the release it is, not a file in place: the quality is the one the grab
// judged, whatever the name says of it (a name that gives it only by its
// extension, or not at all), and with no runtime known for the title it is
// held to the size limit the grab used (decision.FileFacts.Release). As a
// file in place it was held to no size limit then, and a 21.4 GB episode
// shown at 400 MB downloaded in full.
func facts(grabbed decision.Decision, item decision.Item, size int64) decision.FileFacts {
	if n := len(item.EpisodeIDs); item.IsEpisode() && n > 1 {
		size /= int64(n)
	}
	return decision.FileFacts{Title: grabbed.Candidate.Title, QualityID: grabbed.Quality.ID, Size: size, Languages: grabbed.Languages,
		IndexerFlags: grabbed.Candidate.IndexerFlags, QualityStated: true, Release: true}
}

// newMisfits are the fit check's misfits at the real size (atReal, which
// scores score with formats) that the real size brings. One of a kind the
// fit check finds at the size grabbed on too (atGrab, by the profile as it
// is today: then is the release scored so) is the profile's, not the
// size's: a profile edited since the grab (formats added on upgrading, at
// -10000) refuses a download at either size alike, and is left to the
// import. It is the size's only if the real size makes it worse (a lower
// score, a format scored down it didn't match, a size limit more than 5%
// further over), or if the owner took it by hand at the size grabbed on and
// the real size is more than 5% bigger. Any other kind is new unless the
// owner took it, at no worse a size, score or formats
// (decision.OwnerAccepted).
func newMisfits(grabbed, then decision.Decision, atGrab, atReal []decision.Misfit, size int64, score int, formats []decision.FormatMatch) []decision.Misfit {
	was := grabbed.Candidate.Size
	grew := was > 0 && float64(size) > float64(was)*(1+decision.FitMargin)
	known := map[string]bool{}
	for _, m := range atGrab {
		known[m.Code] = true
	}
	var out []decision.Misfit
	for _, m := range atReal {
		switch {
		case known[m.Code]:
			// Taken by hand at the size grabbed on: more than 5% bigger is more
			// than the owner took, for the kinds a size bounds (a refusal for
			// the quality alone isn't one: no size makes it more or less).
			takenSmaller := grew && grabbed.Has(m.Code) && (m.Code == decision.CodeSizeTooLarge || m.Code == decision.CodeScoreBelowMin)
			if !worse(then, m, grew, score, formats) && !takenSmaller {
				continue
			}
		case decision.OwnerAccepted(grabbed, m, size, score, formats):
			continue
		}
		out = append(out, m)
	}
	return out
}

// worse reports whether a misfit found at the size grabbed on too is worse
// at the real size: a size limit more than 5% further over, or a score
// lower than then's, or a format scored below zero that then didn't match.
func worse(then decision.Decision, m decision.Misfit, grew bool, score int, formats []decision.FormatMatch) bool {
	switch m.Code {
	case decision.CodeSizeTooLarge:
		return grew
	case decision.CodeScoreBelowMin:
		if score < then.Score {
			return true
		}
		for _, f := range formats {
			if f.Score < 0 && !slices.ContainsFunc(then.Formats, func(g decision.FormatMatch) bool { return g.ID == f.ID }) {
				return true
			}
		}
	}
	return false
}
