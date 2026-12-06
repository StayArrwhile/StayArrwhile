package decision

import (
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Over a series, a release replaces only whole files that don't fit: a file
// holding E03-E04 goes only with a release covering both, and a release
// that would replace an episode whose file fits is judged by the upgrade
// rule as ever. Episodes with no file don't stop it.
func TestReplacingAnEpisodeFileTakesTheWholeFile(t *testing.T) {
	ctx := &Context{Replace: &Replace{
		Episodes:     map[int64]int64{701: 1, 703: 2, 704: 2},
		FileEpisodes: map[int64][]int64{1: {701}, 2: {703, 704}},
		Fitting:      map[int64]bool{702: true},
	}}
	have := &ExistingFile{QualityID: quality.WEBDL1080p.ID}
	for _, c := range []struct {
		name string
		eps  []int64
		want bool
	}{
		{"E01, whose file doesn't fit", []int64{701}, true},
		{"E03 alone, half of a two-episode file", []int64{703}, false},
		{"E03-E04, the whole file", []int64{703, 704}, true},
		{"E01-E02, with E02's file fitting", []int64{701, 702}, false},
		{"E01 and E05, which has no file", []int64{701, 705}, true},
		{"E05 alone, no file that doesn't fit", []int64{705}, false},
	} {
		it := Item{Kind: "episode", EpisodeIDs: c.eps, Existing: have}
		if got := replacing(ctx, it); got != c.want {
			t.Errorf("%s: replacing %v, want %v", c.name, got, c.want)
		}
	}
	if replacing(&Context{}, Item{Kind: "film", Existing: have}) {
		t.Error("a search that isn't a replace replaces")
	}
	if replacing(&Context{Replace: &Replace{}}, Item{Kind: "film"}) {
		t.Error("a film with no file is replaced")
	}
}
