package decision

import "testing"

// TestOwnerAccepted: a refusal the owner took a release with covers its
// size, score and formats then, not a bigger size, a lower score or a
// format scored down it didn't match.
func TestOwnerAccepted(t *testing.T) {
	x265 := FormatMatch{ID: 4, Name: "x265", Score: -100}
	big := FormatMatch{ID: 9, Name: "Size: over 10 GB", Score: -10000}
	upscaled := FormatMatch{ID: 12, Name: "Upscaled", Score: -10000}
	bonus := FormatMatch{ID: 15, Name: "A bonus", Score: 20000}
	kept := Decision{Candidate: Candidate{Size: 44_400_000_000}, Score: -10000, Formats: []FormatMatch{big},
		Rejections: []Rejection{{Code: CodeScoreBelowMin}, {Code: CodeSizeTooLarge}, {Code: CodeQualityNotAllowed}}}
	overX265 := Decision{Candidate: Candidate{Size: 8 << 30}, Score: -100, Formats: []FormatMatch{x265},
		Rejections: []Rejection{{Code: CodeScoreBelowMin}}}
	over12GB := Decision{Candidate: Candidate{Size: 12_000_000_000}, Score: -10000, Formats: []FormatMatch{big},
		Rejections: []Rejection{{Code: CodeScoreBelowMin}}}
	overUnknown := over12GB
	overUnknown.Candidate.Size = 0
	low, large, quality := Misfit{Code: CodeScoreBelowMin}, Misfit{Code: CodeSizeTooLarge}, Misfit{Code: CodeQualityNotAllowed}
	for _, c := range []struct {
		name    string
		d       Decision
		m       Misfit
		size    int64
		score   int
		formats []FormatMatch
		want    bool
	}{
		{"the score kept", kept, low, 44_400_000_000, -10000, []FormatMatch{big}, true},
		{"a lower score", kept, low, 44_400_000_000, -20000, []FormatMatch{big}, false},
		{"the size kept", kept, large, 44_400_000_000, -10000, nil, true},
		{"within the margin", kept, large, 46_000_000_000, -10000, nil, true},
		{"a bigger size", kept, large, 48_000_000_000, -10000, nil, false},
		{"a file of a pack, smaller than the pack", kept, large, 7_400_000_000, -10000, nil, true},
		{"the quality kept", kept, quality, 1, 0, nil, true},
		{"a refusal never taken", Decision{Candidate: Candidate{Size: 8 << 30}}, low, 8 << 30, -10000, nil, false},
		{"a size refusal with no size to go by", Decision{Rejections: []Rejection{{Code: CodeSizeTooLarge}}}, large, 1, 0, nil, false},
		// One custom format refusal code for every format: taking a release
		// over its x265 format isn't taking it over a size or upscale format.
		{"grabbed by hand over x265, and still only x265", overX265, low, 8 << 30, -100, []FormatMatch{x265}, true},
		{"grabbed by hand over x265, and an upscale too, a bonus making up the score", overX265, low, 8 << 30, -100,
			[]FormatMatch{x265, upscaled, bonus}, false},
		{"grabbed by hand over x265, and over 10 GB too", overX265, low, 44_400_000_000, -10100, []FormatMatch{x265, big}, false},
		// A size format scores every size over its bound alike: a format
		// refusal taken at 12 GB covers about 12 GB, not 44.4 GB.
		{"grabbed by hand over the size format at 12 GB, and 12.5 GB", over12GB, low, 12_500_000_000, -10000, []FormatMatch{big}, true},
		{"grabbed by hand over the size format at 12 GB, and 44.4 GB", over12GB, low, 44_400_000_000, -10000, []FormatMatch{big}, false},
		{"a format refusal taken at no known size", overUnknown, low, 44_400_000_000, -10000, []FormatMatch{big}, true},
	} {
		if got := OwnerAccepted(c.d, c.m, c.size, c.score, c.formats); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
