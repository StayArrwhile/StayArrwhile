package decision

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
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
	// Languages are what is known of the file's: the grab's (its name's and
	// the indexer's), as the library keeps them. Empty, or only "unknown",
	// leaves them to the title.
	Languages []string
	// IndexerFlags are the release's (freeleech, internal…), when known.
	IndexerFlags int
	// QualityStated: the quality is known whatever the title says (the grab
	// judged it, or the file's own name states it), so the quality and size
	// rules apply to it.
	QualityStated bool
	// Release: these are a release's facts, judged as the engine judges a
	// release (the size check judging a download at its real size): with no
	// runtime known for the title, its size limit is the one the grab used,
	// over the runtimes the title likely has, where a file in place isn't
	// held to one.
	Release bool
}

// Misfit is one way a file breaks its profile, in plain words.
type Misfit struct {
	// Code is the engine's rejection code for the same thing in a release:
	// quality_not_allowed, size_too_large or cf_score_below_min.
	Code string `json:"code"`
	Text string `json:"text"`
	// FormatID is the format a score reason names (0: the total, or not a
	// format).
	FormatID int `json:"formatId,omitempty"`
}

// fileInput is what formats see of a file, from one parse of its title.
// Languages the library has only as "unknown" say nothing: the title's
// are read instead.
func fileInput(item Item, f FileFacts) FormatInput {
	p := ParseFor(item, f.Title)
	q, ok := quality.ByID(f.QualityID)
	if !ok {
		q = p.Quality.Quality
	}
	langs := f.Languages
	if !slices.ContainsFunc(langs, func(l string) bool { return l != parser.LangUnknown }) {
		langs = p.Languages
	}
	return FormatInput{
		Title: f.Title, Parsed: p, Quality: q, Languages: ResolveLanguages(langs, item.OriginalLanguage),
		OriginalLanguage: item.OriginalLanguage, Size: f.Size, IndexerFlags: f.IndexerFlags,
	}
}

// FileScore scores a file's custom formats as a grab scores a release of its
// name and size. It returns the matches, the total, and the quality it went
// by: the library's, else the name's.
func FileScore(ctx *Context, item Item, f FileFacts) ([]FormatMatch, int, quality.Quality) {
	in := fileInput(item, f)
	matched, score := ScoreFormats(ctx.Formats, ctx.Profile, in)
	return matched, score, in.Quality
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
//   - formats scored below zero pull its score under the profile's minimum
//     (or, under a minimum above zero, below zero), whatever its size within
//     FitMargin. Each is named, then the total. A score that is under the
//     minimum without them (a renamed file whose name has lost the group or
//     source a format rewards) isn't held against it, and nor is a format
//     that matches only on what the name lacks (all its matching conditions
//     negated: "no release group", "not English").
//
// The quality and size rules apply unless the quality is only a guess from
// a file's extension ("Northlight (2024).mkv", "Northlight (2024)"), which
// says nothing to hold a file to; a source guessed from a resolution
// ("1080p", read as HDTV-1080p) is what the grab judged too.
//
// The item gives the runtime (an episode file's: all its episodes'; the
// caller takes the file's own length, JudgedRuntime), the original
// language and, for a series, the episodes the file holds.
func CheckFit(ctx *Context, item Item, f FileFacts) []Misfit {
	ms, _ := CheckFitScore(ctx, item, f)
	return ms
}

// CheckFitScore is CheckFit, with the file's score as the verdict takes it:
// at the kindest size within FitMargin of its own, so the score agrees
// with the verdict. Scored at its exact size, a file just past a size
// format's bound was kept as fitting while its score missed the cutoff,
// and the release it came from was grabbed again as an upgrade over it.
// The library keeps both from the one look.
func CheckFitScore(ctx *Context, item Item, f FileFacts) ([]Misfit, int) {
	in := fileInput(item, f)
	matched, score, used := FitScore(ctx, in)
	var out []Misfit
	if f.QualityStated || saysQuality(in.Parsed.Quality) {
		if m, ok := qualityMisfit(ctx.Profile, in.Quality); ok {
			out = append(out, m)
		}
		if maxB, on, ok := fitMaxSize(ctx, item, in.Quality.ID, f.Release); ok && maxB > 0 && f.Size > 0 && float64(f.Size) > maxB*(1+FitMargin) {
			out = append(out, Misfit{Code: CodeSizeTooLarge, Text: fmt.Sprintf("%s, over the %s limit for %s on %s",
				ShownBytes(f.Size), ShownBytes(int64(maxB)), in.Quality.Name, on)})
		}
	}
	return append(out, scoreMisfits(ctx, used, matched, score, f.Size)...), score
}

// FitScore scores a file's formats (in, at its size) as the fit check takes
// a score: at the kindest size within FitMargin of its own, since a size
// condition counts only when it holds whichever way the size was rounded.
// It returns the matches, the score and the input they were taken at. A
// file's score is kept so wherever it is set (the library's look, an
// import), so a file kept as fitting isn't one whose cutoff is unmet.
func FitScore(ctx *Context, in FormatInput) ([]FormatMatch, int, FormatInput) {
	matched, score := ScoreFormats(ctx.Formats, ctx.Profile, in)
	used := in
	if in.Size <= 0 {
		return matched, score, used
	}
	for _, sz := range []int64{int64(float64(in.Size) / (1 + FitMargin)), int64(float64(in.Size) * (1 + FitMargin))} {
		g := in
		g.Size = sz
		if m, s := ScoreFormats(ctx.Formats, ctx.Profile, g); s > score {
			matched, score, used = m, s, g
		}
	}
	return matched, score, used
}

// fitMaxSize is a quality's size limit for a file, and what it is for: the
// item's runtime's. A release (FileFacts.Release) is held to the engine's
// own, over the runtimes the title likely has when its runtime isn't known
// (releaseSizeLimits); a file in place isn't judged by size then.
func fitMaxSize(ctx *Context, item Item, qualityID int, release bool) (float64, string, bool) {
	if release {
		_, maxB, _, on, ok := releaseSizeLimits(ctx, item, qualityID)
		return maxB, on, ok
	}
	_, maxB, ok := SizeLimits(ctx, item, qualityID)
	return maxB, sizeSubject(item), ok
}

// saysQuality reports whether a name gives a quality to judge a file by:
// anything but none, or one read from the extension alone.
func saysQuality(q parser.QualityResult) bool {
	return q.Quality.ID != quality.Unknown.ID && !q.FromExtension
}

// JudgedRuntime is the runtime (minutes) a file is held to: its title's, or
// the length read from the file itself when that is longer, up to twice the
// title's runtime (six hours when none is known), so a length read wrong
// doesn't make any size fit.
func JudgedRuntime(runtimeMin, ownMin int) int {
	if ownMin <= runtimeMin {
		return runtimeMin
	}
	most := 360
	if runtimeMin > 0 {
		most = min(most, 2*runtimeMin)
	}
	return max(runtimeMin, min(ownMin, most))
}

func qualityMisfit(p Profile, q quality.Quality) (Misfit, bool) {
	rank, allowed := p.rank(q.ID)
	if allowed || rank < 0 {
		return Misfit{}, false
	}
	if rank > p.HighestAllowedRank() {
		return Misfit{Code: CodeQualityNotAllowed, Text: fmt.Sprintf("%s, above anything %s takes", q.Name, p.Name)}, true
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
// format scored below zero that matches on something the file has, the
// worst first (a size format says the size it judged), then the total. They
// are what pulls it down when the score reaches the minimum without them,
// or, under a minimum above zero, when they take it below zero.
func scoreMisfits(ctx *Context, in FormatInput, matched []FormatMatch, score int, size int64) []Misfit {
	p := ctx.Profile
	if score >= p.MinFormatScore {
		return nil
	}
	var low []FormatMatch
	without := score
	for _, m := range matched {
		if m.Score < 0 && matchesOnWhatItHas(ctx.Formats, m.ID, in) {
			low = append(low, m)
			without -= m.Score
		}
	}
	if len(low) == 0 || (without < p.MinFormatScore && (score >= 0 || without < 0)) {
		return nil // not what pulls it down
	}
	slices.SortStableFunc(low, func(a, b FormatMatch) int {
		return cmp.Or(cmp.Compare(a.Score, b.Score), cmp.Compare(a.Name, b.Name))
	})
	out := make([]Misfit, 0, len(low)+1)
	for _, m := range low {
		text := fmt.Sprintf("Your “%s” format scores it %d", m.Name, m.Score)
		if size > 0 && JudgesSize(ctx.Formats, m.ID) {
			text = fmt.Sprintf("%s, which your “%s” format scores %d", ShownBytes(size), m.Name, m.Score)
		}
		out = append(out, Misfit{Code: CodeScoreBelowMin, Text: text, FormatID: m.ID})
	}
	return append(out, Misfit{Code: CodeScoreBelowMin, Text: fmt.Sprintf("Scores %d, under %s's minimum of %d", score, p.Name, p.MinFormatScore)})
}

// matchesOnWhatItHas reports whether a format that matches does so through
// at least one condition that isn't negated: something the file has, not
// only something its name lacks.
func matchesOnWhatItHas(formats []CustomFormat, id int, in FormatInput) bool {
	for i := range formats {
		if formats[i].ID != id {
			continue
		}
		for j := range formats[i].Specs {
			s := &formats[i].Specs[j]
			if !s.Negate && s.Matches(in) {
				return true
			}
		}
	}
	return false
}

// JudgesSize reports whether a format has a size condition.
func JudgesSize(formats []CustomFormat, id int) bool {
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

// NamedLanguages are the languages a file's names and its release's indexer
// say, together: the known ones, else ["unknown"].
func NamedLanguages(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		for _, x := range l {
			if x != parser.LangUnknown && x != "" && !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
	}
	if len(out) == 0 {
		return []string{parser.LangUnknown}
	}
	slices.Sort(out)
	return out
}
