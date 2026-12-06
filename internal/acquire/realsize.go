package acquire

import (
	"context"
	"encoding/json"
	"slices"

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
	c := j.grabbed.Candidate
	rs = RealSize{Was: c.Size, Release: j.grabbed, Profile: j.dctx.Profile.Name}
	base := baseline(j)
	c.Size = size
	now := decision.Score(j.dctx, j.item, c)
	rs.Release.Candidate, rs.Release.Formats, rs.Release.Score = c, now.Formats, now.Score
	rs.Release.Rejections = stillTaken(base, size, now.Score, now.Formats)
	rs.Misfits = newMisfits(j.dctx, j.item, base, size, now.Score, now.Formats)
	return rs, true, nil
}

// baseline is the release as grabbed, scored by the profile as it is today
// at the size it was grabbed on: what the real size changes is judged
// against it. Against the grab's own score and formats, a profile edited
// since (formats added on upgrading, at -10000) looked like something the
// real size brought, and every download in flight was removed at its first
// poll, "8.6 GB, not the 8.6 GB the indexer showed".
func baseline(j judged) decision.Decision {
	base := j.grabbed
	then := decision.Score(j.dctx, j.item, j.grabbed.Candidate)
	base.Score, base.Formats = then.Score, then.Formats
	return base
}

// stillTaken are the refusals the owner took the release with that still
// hold at the real size and score, base being the release at the size it
// was taken (baseline). Kept with the real size, a refusal taken at a
// smaller size, a better score or fewer formats scored down would cover
// what the owner never saw (a grab by hand over a 50 GB size refusal that
// is 60 GB): those go, so the import asks about them.
func stillTaken(base decision.Decision, size int64, score int, formats []decision.FormatMatch) []decision.Rejection {
	out := make([]decision.Rejection, 0, len(base.Rejections))
	for _, r := range base.Rejections {
		if decision.OwnerAccepted(base, decision.Misfit{Code: r.Code}, size, score, formats) {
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

// facts is a release of size as the fit check reads it: a series' release
// as one of its episode files (its size divided among them).
func facts(grabbed decision.Decision, item decision.Item, size int64) decision.FileFacts {
	if n := len(item.EpisodeIDs); item.IsEpisode() && n > 1 {
		size /= int64(n)
	}
	return decision.FileFacts{Title: grabbed.Candidate.Title, QualityID: grabbed.Quality.ID, Size: size, Languages: grabbed.Languages}
}

// newMisfits are the fit check's misfits at the real size, scoring score
// with formats, that weren't known or accepted at the size the release was
// grabbed on, base being the release at that size as today's profile scores
// it (baseline). A kind the fit check finds at that size too, or the grab
// carried as a refusal (a grab by hand over it, a "Keep downloading"),
// counts only if the real size and score are no worse than then
// (decision.OwnerAccepted). What the real size brings is new; a profile
// edited since isn't.
func newMisfits(dctx *decision.Context, item decision.Item, base decision.Decision, size int64, score int, formats []decision.FormatMatch) []decision.Misfit {
	known := base
	known.Rejections = slices.Clone(base.Rejections)
	for _, m := range decision.CheckFit(dctx, perEpisode(item), facts(base, item, base.Candidate.Size)) {
		known.Rejections = append(known.Rejections, decision.Rejection{Code: m.Code, Message: m.Text})
	}
	var out []decision.Misfit
	for _, m := range decision.CheckFit(dctx, perEpisode(item), facts(base, item, size)) {
		if !decision.OwnerAccepted(known, m, size, score, formats) {
			out = append(out, m)
		}
	}
	return out
}
