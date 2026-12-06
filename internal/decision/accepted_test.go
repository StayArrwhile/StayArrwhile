package decision

import "testing"

// TestOwnerAccepted: a refusal the owner took a release with covers its
// size and score then, not a bigger size or a lower score.
func TestOwnerAccepted(t *testing.T) {
	kept := Decision{Candidate: Candidate{Size: 44_400_000_000}, Score: -10000,
		Rejections: []Rejection{{Code: CodeScoreBelowMin}, {Code: CodeSizeTooLarge}, {Code: CodeQualityNotAllowed}}}
	low, large, quality := Misfit{Code: CodeScoreBelowMin}, Misfit{Code: CodeSizeTooLarge}, Misfit{Code: CodeQualityNotAllowed}
	for _, c := range []struct {
		name  string
		d     Decision
		m     Misfit
		size  int64
		score int
		want  bool
	}{
		{"the score kept", kept, low, 44_400_000_000, -10000, true},
		{"a lower score", kept, low, 44_400_000_000, -20000, false},
		{"the size kept", kept, large, 44_400_000_000, -10000, true},
		{"within the margin", kept, large, 46_000_000_000, -10000, true},
		{"a bigger size", kept, large, 48_000_000_000, -10000, false},
		{"a file of a pack, smaller than the pack", kept, large, 7_400_000_000, -10000, true},
		{"the quality kept", kept, quality, 1, 0, true},
		{"a refusal never taken", Decision{Candidate: Candidate{Size: 8 << 30}}, low, 8 << 30, -10000, false},
		{"a size refusal with no size to go by", Decision{Rejections: []Rejection{{Code: CodeSizeTooLarge}}}, large, 1, 0, false},
	} {
		if got := OwnerAccepted(c.d, c.m, c.size, c.score); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
