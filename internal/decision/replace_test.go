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

// A lower quality goes one step down the profile only: over a 2160p file
// in a profile that takes 1080p and 720p, 1080p, never a DVD. A file of no
// known resolution (Unknown, a CAM) has no step down.
func TestALowerQualityGoesOneStepDown(t *testing.T) {
	p := Profile{Items: Allow(DefaultLadder(), quality.Bluray720p.ID, GroupWEB1080p, quality.Bluray1080p.ID, quality.Bluray2160p.ID, quality.DVD.ID)}
	for _, c := range []struct{ res, want int }{{2160, 1080}, {1080, 720}, {720, 480}, {480, 0}, {0, 0}} {
		if got := LowerFloor(p, c.res); got != c.want {
			t.Errorf("LowerFloor(%dp) = %d, want %d", c.res, got, c.want)
		}
	}
	if got := LowerFloor(Profile{Items: Allow(DefaultLadder(), quality.Bluray2160p.ID)}, 2160); got != 0 {
		t.Errorf("a profile that takes nothing lower: %d", got)
	}
}

// A copy whose size isn't known can't be shown to fit: refused in a
// replace, as a copy that fits only just is.
func TestAReplaceRefusesACopyOfUnknownSize(t *testing.T) {
	ctx := probeCtx(probeHD(), nil)
	ctx.Replace = &Replace{MinResolution: 1080}
	item := northlight
	item.Existing = &ExistingFile{QualityID: quality.Bluray1080p.ID, Size: 42 << 30}
	d := Score(ctx, item, cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size2(0)))
	if !d.Has(CodeNoSpare) {
		t.Fatalf("a copy of unknown size is taken over a file that doesn't fit: %+v", d.Rejections)
	}
	if d := Score(ctx, item, cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size2(8<<30))); d.Has(CodeNoSpare) {
		t.Fatalf("an 8 GiB copy is refused: %+v", d.Rejections)
	}
}

// A release over episode files is held to the highest floor among the
// files it replaces, each file's own: never the series' lowest.
func TestAReleaseIsHeldToTheFloorOfTheFilesItReplaces(t *testing.T) {
	r := &Replace{Episodes: map[int64]int64{701: 1, 702: 2, 703: 2}, FileEpisodes: map[int64][]int64{1: {701}, 2: {702, 703}},
		FileFloor: map[int64]int{1: 2160, 2: 1080}}
	for _, c := range []struct {
		eps  []int64
		want int
	}{{[]int64{701}, 2160}, {[]int64{702, 703}, 1080}, {[]int64{701, 702, 703}, 2160}, {[]int64{704}, 0}} {
		if got := r.Floor(c.eps); got != c.want {
			t.Errorf("Floor(%v) = %d, want %d", c.eps, got, c.want)
		}
	}
	if got := (&Replace{MinResolution: 1080}).Floor(nil); got != 1080 {
		t.Errorf("a film's floor: %d", got)
	}
}
