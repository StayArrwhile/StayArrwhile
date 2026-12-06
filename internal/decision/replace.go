package decision

import (
	"fmt"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Replace is a search for a copy that fits its profile, over a file that
// doesn't (CheckFit): the title page's "Replace with a copy that fits". Over
// that file the engine
// takes the best release that fits, even one of a lower quality than the
// file: its cutoff and the upgrade rule don't apply, since a file that
// breaks the profile is no measure of better. Every other rule holds, and a
// copy must fit with room to spare, so it isn't flagged once it lands.
// Only a replace search sets it, after checking the file still doesn't fit;
// the importer checks again before a lower quality goes in.
type Replace struct {
	// MinResolution is the lowest resolution a film's copy may have: the
	// file's own, or with a lower quality allowed the next one down its
	// profile takes (LowerFloor); 0: any (a file of no known resolution).
	MinResolution int
	// FileFloor is the same for each episode file that doesn't fit (by
	// file id): a release is held to the highest floor among the files it
	// replaces, each file's own and never the series' lowest.
	FileFloor map[int64]int
	// Lower: the floors are one step down (a person allowed it), not the
	// files' own resolutions.
	Lower bool
	// For a series: Episodes maps each episode whose file doesn't fit to
	// that file, FileEpisodes each such file to every episode it holds, and
	// Fitting are the episodes whose file fits. A release replaces only
	// whole files that don't fit (all their episodes), and never an
	// episode whose file fits. Nil for a film.
	Episodes     map[int64]int64
	FileEpisodes map[int64][]int64
	Fitting      map[int64]bool
}

// Replace-only rejection codes (permanent).
const (
	CodeLowerThanFile = "lower_than_file"
	CodeNoSpare       = "replace_no_spare"
)

// replacing reports whether a release is judged as a copy to replace the
// file in place: a replace search, over a file (a film's; for a series,
// only whole files that don't fit, and no episode whose file fits).
func replacing(ctx *Context, item Item) bool {
	r := ctx.Replace
	if r == nil || item.Existing == nil {
		return false
	}
	if !item.IsEpisode() {
		return true
	}
	return r.Covers(item.EpisodeIDs)
}

// Covers reports whether a release over these episodes replaces whole
// files that don't fit (at least one), and no episode whose file fits.
// Episodes with no file don't count against it.
func (r *Replace) Covers(episodeIDs []int64) bool {
	covered := make(map[int64]bool, len(episodeIDs))
	for _, id := range episodeIDs {
		covered[id] = true
	}
	hit := false
	for _, id := range episodeIDs {
		if r.Fitting[id] {
			return false
		}
		f, ok := r.Episodes[id]
		if !ok {
			continue
		}
		for _, other := range r.FileEpisodes[f] {
			if !covered[other] {
				return false
			}
		}
		hit = true
	}
	return hit
}

// Floor is the lowest resolution a release over these episodes (none: a
// film) may have: a film's MinResolution, or the highest floor among the
// episode files that don't fit it would replace (0: any).
func (r *Replace) Floor(episodeIDs []int64) int {
	if len(r.FileFloor) == 0 {
		return r.MinResolution
	}
	floor := 0
	for _, e := range episodeIDs {
		if f, ok := r.Episodes[e]; ok {
			floor = max(floor, r.FileFloor[f])
		}
	}
	return floor
}

// checkLowerThanFile keeps a replacement at the resolution of the file it
// replaces unless the person allowed one step down.
func checkLowerThanFile(s *evalState) string {
	if !s.replace {
		return ""
	}
	floor := s.ctx.Replace.Floor(s.item.EpisodeIDs)
	if floor <= 0 || s.q.Resolution >= floor {
		return ""
	}
	got := "unknown resolution"
	if s.q.Resolution > 0 {
		got = fmt.Sprintf("%dp", s.q.Resolution)
	}
	if s.ctx.Replace.Lower {
		return fmt.Sprintf("%s is more than one step down from your file: %dp is as low as a copy goes", got, floor)
	}
	return fmt.Sprintf("%s is lower than your file's %dp: allow a lower quality to take it", got, floor)
}

// LowerFloor is the resolution a copy may go down to over a file of res
// with a lower quality allowed: the highest one under it the profile takes
// (0: none, or the file's resolution isn't known: no lower to go to).
func LowerFloor(p Profile, res int) int {
	best := 0
	if res <= 0 {
		return 0
	}
	for _, it := range p.Items {
		if !it.Allowed {
			continue
		}
		for _, id := range it.Members() {
			if q, ok := quality.ByID(id); ok && q.Resolution < res && q.Resolution > best {
				best = q.Resolution
			}
		}
	}
	return best
}

// checkNoSpare refuses a replacement that fits only just: 5% more (what a
// rounded size can hide) would put it over a size limit or a size format,
// and the copy would be flagged in turn. One whose size isn't known can't
// be shown to fit, and is refused too.
func checkNoSpare(s *evalState) string {
	if !s.replace {
		return ""
	}
	if s.cand.Size <= 0 {
		return "its size isn't known, so it can't be shown to fit"
	}
	spare := int64(float64(s.cand.Size) * (1 + FitMargin))
	if _, maxB, ok := SizeLimits(s.ctx, s.item, s.q.ID); ok && maxB > 0 && float64(s.cand.Size) <= maxB && float64(spare) > maxB {
		return fmt.Sprintf("%s is within 5%% of the %s limit for %s: a copy that close could land over it",
			ShownBytes(s.cand.Size), ShownBytes(int64(maxB)), s.q.Name)
	}
	min := s.ctx.Profile.MinFormatScore
	if s.score < min {
		return "" // refused for its score already
	}
	_, at := ScoreFormats(s.ctx.Formats, s.ctx.Profile, FormatInput{
		Title: s.cand.Title, Parsed: s.parsed, Quality: s.q, Languages: s.langs, OriginalLanguage: s.item.OriginalLanguage,
		Size: spare, IndexerFlags: s.cand.IndexerFlags,
	})
	if at >= min {
		return ""
	}
	return fmt.Sprintf("%s is within 5%% of your size formats: that close it would score %d, under the minimum of %d", ShownBytes(s.cand.Size), at, min)
}
