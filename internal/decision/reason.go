package decision

import (
	"fmt"
	"slices"
	"strings"
)

// Why a search grabbed nothing, in one line (field notes item 117). The
// ranking puts a release for another title at an allowed quality above
// the right title at a quality the profile doesn't allow, so the first
// rejection said "Couldn't match …" about a title nobody asked for. The
// reason now comes from the closest candidates: the right title (and
// season or year), turned down for quality, seeders, size or the profile.

// mismatched reports whether d is a release for another title.
func (d Decision) mismatched() bool { return d.Has(CodeUnknownItem) }

// closest is ds without the releases for other titles, in their order; all
// of ds when none was for this title.
func closest(ds []Decision) []Decision {
	var out []Decision
	for _, d := range ds {
		if !d.mismatched() {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return ds
	}
	return out
}

// turnedDownFor groups rejection codes for the counts.
var turnedDownFor = map[string]string{
	CodeQualityNotAllowed: "quality", CodeNotUpgrade: "quality", CodeCutoffMet: "quality",
	CodeMinSeeders:   "seeders",
	CodeSizeTooSmall: "size", CodeSizeTooLarge: "size", CodeSizeUnknown: "size",
	CodeScoreBelowMin: "the profile", CodeRequiredFormat: "the profile", CodeWrongLanguage: "the profile",
	CodeWrongEdition: "the profile", CodeHardcodedSubs: "the profile", CodeSeasonPack: "the profile",
}

// groupOrder breaks ties between equal counts.
var groupOrder = []string{"quality", "seeders", "size", "the profile", "other reasons"}

// Reason says why nothing in ds was accepted: the reason the closest
// candidate was turned down, then how many were turned down for what
// ("Bluray-1080p isn't allowed in profile HD · 37 turned down for quality,
// 4 for seeders, 1808 for another title"). It is "" when ds is empty or
// something was accepted.
func Reason(ds []Decision) string {
	if len(ds) == 0 {
		return ""
	}
	for _, d := range ds {
		if d.Accepted() {
			return ""
		}
	}
	cs := closest(ds)
	if len(cs[0].Rejections) == 0 {
		return ""
	}
	lead := cs[0].Rejections[0].Message
	if cs[0].mismatched() || len(ds) == 1 {
		return lead // nothing was this title, or there's only the one
	}
	counts := map[string]int{}
	for _, d := range cs {
		if len(d.Rejections) == 0 {
			continue
		}
		g, ok := turnedDownFor[d.Rejections[0].Code]
		if !ok {
			g = "other reasons"
		}
		counts[g]++
	}
	groups := slices.Clone(groupOrder)
	groups = slices.DeleteFunc(groups, func(g string) bool { return counts[g] == 0 })
	slices.SortStableFunc(groups, func(a, b string) int { return counts[b] - counts[a] })
	if len(groups) > 3 {
		groups = groups[:3]
	}
	var parts []string
	for i, g := range groups {
		if i == 0 {
			parts = append(parts, fmt.Sprintf("%d turned down for %s", counts[g], g))
		} else {
			parts = append(parts, fmt.Sprintf("%d for %s", counts[g], g))
		}
	}
	if other := len(ds) - len(cs); other > 0 {
		if len(parts) == 0 {
			parts = append(parts, fmt.Sprintf("%d turned down for another title", other))
		} else {
			parts = append(parts, fmt.Sprintf("%d for another title", other))
		}
	}
	return lead + " · " + strings.Join(parts, ", ")
}
