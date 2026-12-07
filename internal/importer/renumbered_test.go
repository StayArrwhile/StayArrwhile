package importer

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestOrderRenamesNeverLandsOneFileOnAnother: every step of the chains
// orderRenames gives renames a file to a name nothing has at that moment,
// for a chain (a split), a swap, a longer loop, a chain and a loop
// together, and two files wanting one name (left out). Played on a map
// of names, which refuses a taken one as the disk does.
func TestOrderRenamesNeverLandsOneFileOnAnother(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("lib", "Season 01")
	ep := func(n int) string { return filepath.Join(dir, fmt.Sprintf("S01E%02d.mkv", n)) }
	for _, tc := range []struct {
		name    string
		moves   map[int]int // old number → new number, one file each
		clashes int
	}{
		{"a split: each up one", map[int]int{2: 3, 3: 4, 4: 5}, 0},
		{"a swap", map[int]int{2: 3, 3: 2}, 0},
		{"one moved earlier, the rest up one", map[int]int{5: 2, 2: 3, 3: 4, 4: 5}, 0},
		{"a chain and a loop", map[int]int{1: 2, 2: 7, 3: 4, 4: 3}, 0},
		{"two files wanting one name", map[int]int{2: 4, 3: 4, 5: 6}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			disk := map[string]int{} // name → the file there
			var plans []*renumberedRename
			id := int64(0)
			for from, to := range tc.moves {
				id++
				disk[strings.ToLower(ep(from))] = from
				plans = append(plans, &renumberedRename{mf: dbgen.MediaFile{ID: id}, from: ep(from), to: ep(to)})
			}
			chains, clashes := orderRenames(plans)
			if len(clashes) != tc.clashes {
				t.Fatalf("%d clashes, want %d", len(clashes), tc.clashes)
			}
			final := 0
			for _, c := range chains {
				for _, st := range c {
					src, dst := strings.ToLower(st.src), strings.ToLower(st.dst)
					f, ok := disk[src]
					if !ok {
						t.Fatalf("step %s → %s: nothing at %s", st.src, st.dst, st.src)
					}
					if other, taken := disk[dst]; taken {
						t.Fatalf("step %s → %s lands on file %d", st.src, st.dst, other)
					}
					delete(disk, src)
					disk[dst] = f
					if st.final {
						final++
					}
				}
			}
			if want := len(tc.moves) - tc.clashes; final != want {
				t.Errorf("%d files reached their new names, want %d", final, want)
			}
			out := map[*renumberedRename]bool{}
			for _, c := range clashes {
				out[c] = true
			}
			for _, p := range plans {
				if !out[p] && disk[strings.ToLower(p.to)] != numberOf(p.from) {
					t.Errorf("%s holds file %d, want the one from %s", p.to, disk[strings.ToLower(p.to)], p.from)
				}
			}
			for name := range disk {
				if strings.Contains(name, "stayarr-renumbering-") {
					t.Errorf("%s is left under a temporary name", name)
				}
			}
		})
	}
}

func numberOf(p string) int {
	var n int
	_, _ = fmt.Sscanf(filepath.Base(p), "S01E%02d.mkv", &n)
	return n
}

// TestNamedAfterSuffix: what counts as named after a video: its subtitles,
// .nfo and "-thumb" artwork, in any case; not a longer name, nor another
// episode's ("S01E02-E03").
func TestNamedAfterSuffix(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"Undertow - S01E02.en.srt":     true,
		"undertow - s01e02.NFO":        true,
		"Undertow - S01E02-thumb.jpg":  true,
		"Undertow - S01E02.trickplay":  true,
		"Undertow - S01E02-E03.mkv":    false,
		"Undertow - S01E02 - Title.en": false,
		"Undertow - S01E020.mkv":       false,
		"Undertow - S01E02":            false,
	} {
		if _, got := namedAfterSuffix(name, "Undertow - S01E02"); got != want {
			t.Errorf("%q named after Undertow - S01E02: %v, want %v", name, got, want)
		}
	}
}

// TestAClashNamesBothFilesAndDeletesNeither: two files whose new names
// differ only by extension clash (a name is a name without its
// extension). Each one's line names the other, and never says to delete
// either: both are library videos on record.
func TestAClashNamesBothFilesAndDeletesNeither(t *testing.T) {
	t.Parallel()
	dir := filepath.Join("lib", "Season 01")
	a := &renumberedRename{mf: dbgen.MediaFile{ID: 1}, eps: []dbgen.Episode{{SeasonNumber: 1, EpisodeNumber: 3}},
		from: filepath.Join(dir, "S01E02.mp4"), to: filepath.Join(dir, "S01E03.mp4")}
	b := &renumberedRename{mf: dbgen.MediaFile{ID: 2}, eps: []dbgen.Episode{{SeasonNumber: 1, EpisodeNumber: 4}},
		from: filepath.Join(dir, "S01E05.mkv"), to: filepath.Join(dir, "s01e03.mkv")}
	_, clashes := orderRenames([]*renumberedRename{a, b})
	if len(clashes) != 2 {
		t.Fatalf("%d clashes, want both files", len(clashes))
	}
	for p, other := range map[*renumberedRename]string{a: "S01E04's file, S01E05.mkv", b: "S01E03's file, S01E02.mp4"} {
		msg := clashProblem(p, clashes).Error()
		if !strings.Contains(msg, other) || strings.Contains(strings.ToLower(msg), "delete") {
			t.Errorf("file %d's line says %q: want it to name %s, and nothing about deleting", p.mf.ID, msg, other)
		}
	}
}
