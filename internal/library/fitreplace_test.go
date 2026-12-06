package library

import (
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// What a card and Select mode leave alone, and why.
func TestAFileOfferedForAReplace(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	big := []decision.Misfit{{Code: decision.CodeScoreBelowMin, Text: "Scores -10000, under HD-1080p's minimum of 0"}}
	above := []decision.Misfit{{Code: decision.CodeQualityNotAllowed, Text: "Remux-2160p, above anything HD-1080p takes", Above: true}}
	for _, c := range []struct {
		name  string
		m     Misfit
		above bool
		want  string
	}{
		{"one that doesn't fit", Misfit{Fit: FileFit{Reasons: big}}, false, ""},
		{"kept", Misfit{Fit: FileFit{Reasons: big, Kept: true}}, false, SkipKept},
		{"itself a replacement", Misfit{Fit: FileFit{Reasons: big}, CameByReplace: true}, false, SkipReplaced},
		{"a quality above the profile", Misfit{Fit: FileFit{Reasons: above}}, false, SkipAbove},
		{"a quality above the profile, ticked", Misfit{Fit: FileFit{Reasons: above}}, true, ""},
		{"a copy on its way", Misfit{Fit: FileFit{Reasons: big}, ReplaceWanted: 1}, false, SkipWanted},
		{"nothing fitted three days ago", Misfit{Fit: FileFit{Reasons: big, SearchNote: "nothing found", SearchedAt: now.AddDate(0, 0, -3).UnixMilli()}}, false, SkipRecent},
		{"nothing fitted eight days ago", Misfit{Fit: FileFit{Reasons: big, SearchNote: "nothing found", SearchedAt: now.AddDate(0, 0, -8).UnixMilli()}}, false, ""},
	} {
		if got := c.m.Skip(now, c.above); got != c.want {
			t.Errorf("%s: skip %q, want %q", c.name, got, c.want)
		}
	}
}
