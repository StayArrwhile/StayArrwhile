package importer

// The pack rule of the import guard: a pack grabbed by hand over a size
// objection is seen when its videos add up to what it was listed at.

import (
	"context"
	"fmt"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

const gibB = float64(1 << 30)

// A pack grabbed by hand over the "over 10 GB" format, with files of the
// given sizes (GiB), listed at `listed` GiB and covering n episodes at the
// grab. Returns which files are left out. double marks files twice as long
// (ffprobe says so).
func handGrabbedPack(t *testing.T, sizes []float64, listed float64, n int, double map[int]bool) (in, out []string) {
	t.Helper()
	return handGrabbedPackUnder(t, 0, sizes, listed, n, double)
}

// handGrabbedPackUnder is handGrabbedPack with Remux-1080p limited to
// maxMiB a minute (0: no limit, as by default).
func handGrabbedPackUnder(t *testing.T, maxMiB float64, sizes []float64, listed float64, n int, double map[int]bool) (in, out []string) {
	t.Helper()
	dctx := guardCtx(map[string]int{decision.FormatOver10GB: -10000})
	if maxMiB > 0 {
		d := dctx.Definitions[quality.Remux1080p.ID]
		d.MaxSize = maxMiB
		dctx.Definitions[quality.Remux1080p.ID] = d
	}
	var over int
	for _, f := range dctx.Formats {
		if f.Name == decision.FormatOver10GB {
			over = f.ID
		}
	}
	dctx.Profile.Items = decision.Allow(decision.DefaultLadder(), decision.GroupWEB1080p, quality.Bluray1080p.ID, quality.Remux1080p.ID)
	pack := "Undertow.S01.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1-GRP"
	ids := make([]int64, n)
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	grabbed := decision.Decision{Candidate: decision.Candidate{Title: pack, Size: int64(listed * gibB)}, Quality: quality.Remux1080p, Parsed: parser.ParseEpisode(pack),
		Formats:    []decision.FormatMatch{{ID: over, Name: decision.FormatOver10GB, Score: -10000}},
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin}}, EpisodeIDs: ids}
	var whole int64
	for _, g := range sizes {
		whole += int64(g * gibB)
	}
	for i, g := range sizes {
		name := fmt.Sprintf("/downloads/x/Undertow.S01E%02d.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1-GRP.mkv", i+1)
		item := decision.Item{Kind: "episode", ID: 9, RuntimeMin: 55, OriginalLanguage: "english", EpisodeIDs: []int64{ids[i]}}
		mins := 55.0
		if double[i] {
			mins = 110
		}
		im := &Importer{Probe: func(context.Context, string) (mediainfo.Facts, error) {
			return mediainfo.Facts{Duration: mins * 60}, nil
		}}
		f := grabFacts(item, pack, grabbed, nil, quality.Remux1080p, FileInfo{Name: name, Size: int64(g * gibB)})
		keep, hold := im.judge(context.Background(), dctx, item, f, name, grabbed, Options{}, whole)
		if hold {
			out = append(out, fmt.Sprintf("E%02d %.1f GiB: %s", i+1, g, misfitWords(keep)))
		} else {
			in = append(in, fmt.Sprintf("E%02d %.1f GiB (kept %d)", i+1, g, len(keep)))
		}
	}
	return in, out
}

// A pack that adds up goes in, a double-length opener at the pack's rate
// too. A file far over its quality's size limit is held all the same, on
// that limit, which the grab didn't object to; with no limit for the
// quality (Remux-1080p has none by default), a pack that adds up is what
// the person took.
func TestFitGuardKeepsAPackThatAddsUpAndHoldsAFileOverItsLimit(t *testing.T) {
	if _, out := handGrabbedPack(t, []float64{12.5, 13, 14, 14.5, 15, 15, 15.5, 16, 17, 17.5}, 150, 10, nil); len(out) > 0 {
		t.Errorf("a pack of ten that adds up: left out %v", out)
	}
	if _, out := handGrabbedPack(t, []float64{30, 15, 15, 15, 15, 15, 15, 15, 15, 15}, 165, 10, map[int]bool{0: true}); len(out) > 0 {
		t.Errorf("a double-length opener at exactly twice the others: left out %v", out)
	}
	// One file that is most of the pack, among small ones: held on its
	// quality's limit (400 MiB a minute here), the rest go in.
	lopsided := []float64{140, 1.1, 1.1, 1.1, 1.1, 1.1, 1.1, 1.1, 1.1, 1.1}
	if _, out := handGrabbedPackUnder(t, 400, lopsided, 150, 10, nil); len(out) != 1 {
		t.Errorf("a 140 GiB file in a 150 GiB pack of ten, its quality limited: left out %v", out)
	}
	if _, out := handGrabbedPack(t, lopsided, 150, 10, nil); len(out) != 0 {
		t.Errorf("a pack that adds up, its quality unlimited: left out %v", out)
	}
}

// An honest pack whose double-length opener runs at the rate of its
// largest regular episode (regular ones 12.5 to 17.5 GiB, the opener
// 35 GiB = 2 x 17.5): the pack adds up to what it was listed at.
func TestFitGuardKeepsADoubleLengthOpenerOfAPackThatAddsUp(t *testing.T) {
	sizes := []float64{35, 13, 14, 14.5, 15, 15, 15.5, 16, 17, 17.5} // E01 is 110 min
	var sum float64
	for _, s := range sizes {
		sum += s
	}
	in, out := handGrabbedPack(t, sizes, sum, 10, map[int]bool{0: true})
	t.Logf("listed %.1f GiB; in: %v", sum, in)
	if len(out) > 0 {
		t.Errorf("ten episodes, listed %.1f GiB, adds up: the double-length opener is left out: %v", sum, out)
	}
	// A 22-episode season: the opener only 7%% over twice the average.
	sizes = []float64{32}
	sum = 32
	for i := 0; i < 21; i++ {
		sizes = append(sizes, 15)
		sum += 15
	}
	_, out = handGrabbedPack(t, sizes, sum, 22, map[int]bool{0: true})
	if len(out) > 0 {
		t.Errorf("22 episodes of 15 GiB and a double-length opener of 32 GiB, listed %.0f GiB, adds up: left out: %v", sum, out)
	}
}

// The download's only main video, named as one episode, the size of the
// whole pack: it isn't the pack the person took.
func TestFitGuardHoldsALoneFileForAPackOfMany(t *testing.T) {
	in, out := handGrabbedPack(t, []float64{150}, 150, 10, nil)
	t.Logf("in: %v out: %v", in, out)
	if len(in) > 0 {
		t.Errorf("a pack of ten listed at 150 GiB that holds one 150 GiB S01E01: it goes in as that episode, kept: %v", in)
	}
}

// A pack that holds half of the episodes the grab counted (a season still
// airing, taken by hand), adding up to what it was listed at: all of it
// goes in (held to twice an even share of the grab's count, the larger
// half was left out).
func TestFitGuardKeepsAPackOfHalfTheSeasonThatAddsUp(t *testing.T) {
	sizes := []float64{25, 26, 28, 29, 30, 30, 30, 31, 32, 34, 35} // 11 files, 330 GiB
	in, out := handGrabbedPack(t, sizes, 330, 22, nil)
	t.Logf("in: %v", in)
	if len(out) > 0 {
		t.Errorf("11 files adding up to the 330 GiB listed, the grab counted 22 episodes: %d left out: %v", len(out), out)
	}
}
