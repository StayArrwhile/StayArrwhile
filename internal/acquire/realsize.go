package acquire

import (
	"context"
	"encoding/json"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

// RealSize is a grab judged again at the size its download client reports.
// A grab is judged on the size the indexer gives, and an indexer page can
// give the wrong one (1337x's "21.4 GB" read as 21 bytes): a 44 GB release
// the profile turns down was grabbed as a 44-byte one, and nothing looked
// at its size again until it had replaced a good file.
type RealSize struct {
	// Misfits are the ways the release breaks its profile at its real size
	// that it didn't at the size it was grabbed on, as the fit check says
	// them (decision.CheckFit). None: the real size changes nothing.
	Misfits []decision.Misfit
	// Release is the grab's decision with the real size, and the formats
	// and score the engine gives it at that size.
	Release decision.Decision
	// Was is the size the release was grabbed on.
	Was int64
	// Profile names the profile it was judged by.
	Profile string
}

// AtRealSize judges download d's release again at size, its real size, as
// the fit check judges a file: films whole, a series' release per episode
// (its size divided among the episodes it holds, each held to one
// episode's runtime), so a season pack is judged as the episode files it
// will be imported as. ok is false when there is nothing to judge: no
// grab record, music, or a title no longer in the library.
func (s *Service) AtRealSize(ctx context.Context, d dbgen.Download, size int64) (rs RealSize, ok bool, err error) {
	var grabbed decision.Decision
	if err := json.Unmarshal([]byte(d.ReleaseJson), &grabbed); err != nil || grabbed.Candidate.Title == "" || size <= 0 {
		return RealSize{}, false, nil
	}
	var dctx *decision.Context
	var item decision.Item
	switch d.ItemKind {
	case "film":
		film, err := s.Films.Get(ctx, d.ItemID)
		if err != nil {
			return RealSize{}, false, nil
		}
		if item, err = s.Films.Item(ctx, film); err != nil {
			return RealSize{}, false, err
		}
		if dctx, err = s.Profiles.ItemContext(ctx, film.ProfileID, "film", film.ID, "auto"); err != nil {
			return RealSize{}, false, err
		}
	case "series":
		if s.Series == nil {
			return RealSize{}, false, nil
		}
		sr, err := s.Series.Get(ctx, d.ItemID)
		if err != nil {
			return RealSize{}, false, nil
		}
		st, err := s.seriesState(ctx, sr)
		if err != nil {
			return RealSize{}, false, err
		}
		if item, err = s.seriesItem(ctx, st, library.ParseFor(grabbed.Candidate.Title), seriesRequest{}); err != nil {
			return RealSize{}, false, err
		}
		if dctx, err = s.Profiles.SeriesContext(ctx, sr.ProfileID, sr.ID, "auto"); err != nil {
			return RealSize{}, false, err
		}
	default:
		return RealSize{}, false, nil
	}
	// Judged as at the grab, without asking TMDB about a name with no year
	// again: only the size has changed.
	item.OtherFilms = nil
	c := grabbed.Candidate
	rs = RealSize{Was: c.Size, Release: grabbed, Profile: dctx.Profile.Name}
	c.Size = size
	now := decision.Score(dctx, item, c)
	rs.Release.Candidate, rs.Release.Formats, rs.Release.Score = c, now.Formats, now.Score
	rs.Misfits = newMisfits(dctx, item, grabbed, rs.Was, size)
	return rs, true, nil
}

// newMisfits are the fit check's misfits at the real size whose kind it
// doesn't find at the size the release was grabbed on: what the real size
// brings, not what was known (a release grabbed by hand over a refusal, a
// profile edited since). A series' release is judged per episode.
func newMisfits(dctx *decision.Context, item decision.Item, grabbed decision.Decision, was, size int64) []decision.Misfit {
	per := int64(1)
	if item.IsEpisode() && len(item.EpisodeIDs) > 1 {
		per = int64(len(item.EpisodeIDs))
		item.RuntimeMin /= len(item.EpisodeIDs)
	}
	facts := func(n int64) decision.FileFacts {
		return decision.FileFacts{Title: grabbed.Candidate.Title, QualityID: grabbed.Quality.ID, Size: n / per, Languages: grabbed.Languages}
	}
	known := map[string]bool{}
	for _, m := range decision.CheckFit(dctx, item, facts(was)) {
		known[m.Code] = true
	}
	for _, r := range grabbed.Rejections {
		known[r.Code] = true // refused at the grab, and grabbed by hand all the same
	}
	var out []decision.Misfit
	for _, m := range decision.CheckFit(dctx, item, facts(size)) {
		if !known[m.Code] {
			out = append(out, m)
		}
	}
	return out
}
