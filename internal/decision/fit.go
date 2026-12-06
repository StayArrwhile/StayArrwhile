package decision

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// The fit check: whether a film's or an episode's file in place still fits
// its title's profile as the profile stands today. A file grabbed before a
// size was read right, or before a format was added, can break the profile
// it lives under, and the upgrade search never touches it: it only looks
// for something better. The check reads the file the way a grab reads a
// release, with the same formats, size limits and ladder, so a file that
// doesn't fit is one the engine would turn down as a release today.

// FileFacts is a library file as the fit check and the file scores read it.
type FileFacts struct {
	// Title is the release the file came from, else the file's own name.
	Title     string
	QualityID int
	Size      int64
	// Languages are the file's, as the library keeps them; empty: the
	// name's.
	Languages []string
}

// Misfit is one way a file breaks its profile, in plain words.
type Misfit struct {
	// Code is the engine's rejection code for the same thing in a release:
	// quality_not_allowed, size_too_large or cf_score_below_min.
	Code string `json:"code"`
	Text string `json:"text"`
	// Above: the quality is above anything the profile takes. A copy that
	// fits is a lower quality, so it is replaced only when a person says.
	Above bool `json:"above,omitempty"`
}

// FileScore scores a file's custom formats as a grab scores a release of its
// name and size. It returns the matches, the total, and the quality it went
// by: the library's, else the name's.
func FileScore(ctx *Context, item Item, f FileFacts) ([]FormatMatch, int, quality.Quality) {
	p := ParseFor(item, f.Title)
	q, ok := quality.ByID(f.QualityID)
	if !ok {
		q = p.Quality.Quality
	}
	langs := f.Languages
	if len(langs) == 0 {
		langs = p.Languages
	}
	matched, score := ScoreFormats(ctx.Formats, ctx.Profile, FormatInput{
		Title: f.Title, Parsed: p, Quality: q, Languages: ResolveLanguages(langs, item.OriginalLanguage),
		OriginalLanguage: item.OriginalLanguage, Size: f.Size,
	})
	return matched, score, q
}

// FitMargin is how far past a size limit, or a size condition's bound, a
// file must be before it doesn't fit: indexers round sizes ("9.9 GB" is
// often a 10.05 GiB file), so a file at the edge of what its release was
// judged by isn't flagged for it.
const FitMargin = 0.05

// CheckFit says how a file in place breaks its title's profile, or nothing
// when it fits. A file doesn't fit when:
//   - its quality is one the profile doesn't take and no upgrade will
//     replace: above anything the profile takes, at or past its cutoff, or
//     under a profile with upgrades off (a quality below what the profile
//     takes is the upgrade search's to replace, so it isn't one);
//   - it is more than FitMargin over its quality's size limit for the
//     item's runtime (none known: not judged by size);
//   - formats scored below zero pull its score under the profile's minimum,
//     whatever its size within FitMargin. Each is named, then the total. A
//     score that is under the minimum without them (a renamed file whose name
//     has lost the group or source a format rewards) isn't held against it.
//
// The item gives the runtime (an episode file's: all its episodes'; the
// caller takes the file's own duration when that is longer), the original
// language and, for a series, the episodes the file holds.
func CheckFit(ctx *Context, item Item, f FileFacts) []Misfit {
	matched, score, q := FileScore(ctx, item, f)
	var out []Misfit
	if m, ok := qualityMisfit(ctx.Profile, q); ok {
		out = append(out, m)
	}
	if _, maxB, ok := SizeLimits(ctx, item, q.ID); ok && maxB > 0 && f.Size > 0 && float64(f.Size) > maxB*(1+FitMargin) {
		out = append(out, Misfit{Code: CodeSizeTooLarge, Text: fmt.Sprintf("%s, over the %s limit for %s on %s",
			ShownBytes(f.Size), ShownBytes(int64(maxB)), q.Name, sizeSubject(item))})
	}
	// The score at the kindest size within the margin: a size condition
	// counts only when it holds whichever way the size was rounded.
	for _, sz := range []int64{int64(float64(f.Size) / (1 + FitMargin)), int64(float64(f.Size) * (1 + FitMargin))} {
		if f.Size <= 0 {
			break
		}
		g := f
		g.Size = sz
		if m, s, _ := FileScore(ctx, item, g); s > score {
			matched, score = m, s
		}
	}
	return append(out, scoreMisfits(ctx, matched, score, f.Size)...)
}

func qualityMisfit(p Profile, q quality.Quality) (Misfit, bool) {
	rank, allowed := p.rank(q.ID)
	if allowed || rank < 0 {
		return Misfit{}, false
	}
	if rank > p.HighestAllowedRank() {
		return Misfit{Code: CodeQualityNotAllowed, Text: fmt.Sprintf("%s, above anything %s takes", q.Name, p.Name), Above: true}, true
	}
	// Below the best the profile takes: the upgrade search looks for a
	// better copy, unless the profile's upgrades are off or the file is at
	// its cutoff already (then nothing ever replaces it).
	if p.UpgradeAllowed && rank < p.cutoffRank() {
		return Misfit{}, false
	}
	return Misfit{Code: CodeQualityNotAllowed, Text: fmt.Sprintf("%s, which %s doesn't take", q.Name, p.Name)}, true
}

// scoreMisfits names what pulls a score under the profile's minimum: each
// format scored below zero, the worst first (a size format says the size it
// judged), then the total.
func scoreMisfits(ctx *Context, matched []FormatMatch, score int, size int64) []Misfit {
	p := ctx.Profile
	if score >= p.MinFormatScore {
		return nil
	}
	var low []FormatMatch
	without := score
	for _, m := range matched {
		if m.Score < 0 {
			low = append(low, m)
			without -= m.Score
		}
	}
	if without < p.MinFormatScore {
		return nil // under the minimum without them: not what pulls it down
	}
	slices.SortStableFunc(low, func(a, b FormatMatch) int {
		return cmp.Or(cmp.Compare(a.Score, b.Score), cmp.Compare(a.Name, b.Name))
	})
	out := make([]Misfit, 0, len(low)+1)
	for _, m := range low {
		text := fmt.Sprintf("Your “%s” format scores it %d", m.Name, m.Score)
		if size > 0 && judgesSize(ctx.Formats, m.ID) {
			text = fmt.Sprintf("%s, which your “%s” format scores %d", ShownBytes(size), m.Name, m.Score)
		}
		out = append(out, Misfit{Code: CodeScoreBelowMin, Text: text})
	}
	return append(out, Misfit{Code: CodeScoreBelowMin, Text: fmt.Sprintf("Scores %d, under %s's minimum of %d", score, p.Name, p.MinFormatScore)})
}

// judgesSize reports whether a format has a size condition.
func judgesSize(formats []CustomFormat, id int) bool {
	for _, f := range formats {
		if f.ID != id {
			continue
		}
		for _, s := range f.Specs {
			if s.Implementation == SpecSize {
				return true
			}
		}
	}
	return false
}
