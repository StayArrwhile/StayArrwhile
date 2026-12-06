package inbox

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

func writeAlbum(t *testing.T, dir string, spec testfakes.AlbumSpec) {
	t.Helper()
	for _, f := range testfakes.AlbumFiles(spec) {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.Content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// The albums an inbox holds, read the ways people drop music in: a folder
// per album, disc folders, Artist/Album folders, loose tracks of two
// albums (told apart by their tags), loose tracks with no tags, and the
// folders a NAS keeps. Only names, sizes, times and tags are read.
func TestUnitsReadAnInboxTheWaysMusicIsDroppedIn(t *testing.T) {
	inbox := t.TempDir()
	tr := testfakes.NightswimmerTracks
	writeAlbum(t, filepath.Join(inbox, "Glass Weather"), testfakes.AlbumSpec{Artist: "The Northern Arc", Album: "Glass Weather", Tracks: tr[:3]})
	writeAlbum(t, filepath.Join(inbox, "Live at Pier Hall"), testfakes.AlbumSpec{Artist: "The Northern Arc", Album: "Live at Pier Hall", Tracks: tr[:2], Folder: "CD1"})
	writeAlbum(t, filepath.Join(inbox, "Live at Pier Hall"), testfakes.AlbumSpec{Artist: "The Northern Arc", Album: "Live at Pier Hall", Tracks: tr[2:4], Folder: "CD2"})
	writeAlbum(t, filepath.Join(inbox, "Brightwater", "Brightwater I"), testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater I", Tracks: tr[:2]})
	writeAlbum(t, filepath.Join(inbox, "Brightwater", "Brightwater II"), testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater II", Tracks: tr[2:5]})
	writeAlbum(t, filepath.Join(inbox, "Brightwater"), testfakes.AlbumSpec{Artist: "Brightwater", Album: "Spindrift", Tracks: tr[5:6]}) // a loose single beside them
	writeAlbum(t, inbox, testfakes.AlbumSpec{Artist: "Moth & Lantern", Album: "Moth & Lantern", Tracks: tr[:2]})
	writeAlbum(t, filepath.Join(inbox, "x"), testfakes.AlbumSpec{Artist: "Lighthouse Choir", Album: "Fog Signals", Tracks: tr[:1]})
	if err := os.Rename(filepath.Join(inbox, "x", "01 - Nightswimmer.flac"), filepath.Join(inbox, "01 - Fog Signals.flac")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(inbox, "x")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inbox, "untagged.flac"), testfakes.FLAC(testfakes.FLACSpec{DurationMs: 60_000}), 0o644); err != nil {
		t.Fatal(err)
	}
	writeAlbum(t, filepath.Join(inbox, "@eaDir"), testfakes.AlbumSpec{Artist: "NAS", Album: "Thumbs", Tracks: tr[:1]})
	if err := os.MkdirAll(filepath.Join(inbox, "Scans"), 0o755); err != nil { // no audio: not an album
		t.Fatal(err)
	}

	units, err := Units(context.Background(), inbox, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, u := range units {
		got[u.Name] = len(u.Files)
		if u.Stamp == "" || u.Size == 0 || u.Newest.IsZero() {
			t.Errorf("%s: no stamp, size or time: %+v", u.Name, u)
		}
	}
	want := map[string]int{
		"Glass Weather":                                  3,
		"Live at Pier Hall":                              4, // its two disc folders, one album
		"Brightwater I":                                  2,
		"Brightwater II":                                 3,
		"Brightwater - Spindrift":                        1,
		"Moth & Lantern - Moth & Lantern":                2,
		"Lighthouse Choir - Fog Signals":                 1,
		"Loose tracks whose tags don't name their album": 1,
	}
	if len(got) != len(want) {
		names := make([]string, 0, len(got))
		for n := range got {
			names = append(names, n)
		}
		sort.Strings(names)
		t.Fatalf("units: %v", names)
	}
	for n, f := range want {
		if got[n] != f {
			t.Errorf("%s: %d files, want %d", n, got[n], f)
		}
	}

	// A file that changes changes the unit's stamp.
	var gw Unit
	for _, u := range units {
		if u.Name == "Glass Weather" {
			gw = u
		}
	}
	if Stamp(gw) != gw.Stamp {
		t.Fatal("the stamp changed with nothing changed")
	}
	if err := os.WriteFile(gw.Files[0], []byte("re-ripped"), 0o644); err != nil {
		t.Fatal(err)
	}
	if Stamp(gw) == gw.Stamp {
		t.Error("a changed file left the stamp as it was")
	}
	// A missing inbox holds nothing, and isn't an error.
	if us, err := Units(context.Background(), filepath.Join(inbox, "nope"), nil); err != nil || len(us) != 0 {
		t.Errorf("a missing inbox: %v %v", us, err)
	}
}

func TestInside(t *testing.T) {
	root := filepath.Join(t.TempDir(), "music")
	for p, want := range map[string]bool{
		filepath.Join(root, "A", "b.flac"):       true,
		root:                                     true,
		filepath.Join(root, "..", "music2", "x"): false,
		filepath.Join(root, "..", "x"):           false,
		filepath.Join(root+"x", "y"):             false,
	} {
		if inside(root, p) != want {
			t.Errorf("inside(%s, %s) = %v", root, p, !want)
		}
	}
}

// decide: sure only when the best guess clears the import's bar and no
// other album comes within Margin, unless the year picks it out.
func TestDecide(t *testing.T) {
	g := func(conf int, clears, yearFits bool) Guess {
		return Guess{Confidence: conf, Clears: clears, yearFits: yearFits, Why: "x"}
	}
	for _, c := range []struct {
		name    string
		guesses []Guess
		want    string
	}{
		{"one that clears", []Guess{g(95, true, false)}, StateSure},
		{"one that doesn't", []Guess{g(70, false, false)}, StateUnsure},
		{"a rival within the margin", []Guess{g(95, true, false), g(92, true, false)}, StateUnsure},
		{"a rival well behind", []Guess{g(95, true, false), g(80, true, false)}, StateSure},
		{"the year picks it", []Guess{g(95, true, true), g(93, true, false)}, StateSure},
		{"the year picks both", []Guess{g(95, true, true), g(93, true, true)}, StateUnsure},
	} {
		if got, _ := decide(Verdict{Year: 2020}, c.guesses, false); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if got, _ := decide(Verdict{}, []Guess{g(90, true, false), g(90, true, false)}, true); got != StateSure {
		t.Errorf("MusicBrainz ids in the tags: %s", got)
	}
}

// A listing that couldn't read a folder under the inbox says so (complete
// false), so a look forgets nothing that time: the album may still be in
// it.
func TestAListingThatMissedAFolderSaysSo(t *testing.T) {
	inbox := t.TempDir()
	writeAlbum(t, filepath.Join(inbox, "Glass Weather"), testfakes.AlbumSpec{Artist: "The Northern Arc", Album: "Glass Weather", Tracks: testfakes.GlassWeatherTracks})
	locked := filepath.Join(inbox, "Artist", "Locked")
	writeAlbum(t, locked, testfakes.AlbumSpec{Artist: "Artist", Album: "Locked", Tracks: testfakes.GlassWeatherTracks[:2]})
	_, complete, err := UnitsRead(context.Background(), inbox, nil)
	if err != nil || !complete {
		t.Fatalf("every folder readable: complete %v, %v", complete, err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("this system reads a folder whose permissions forbid it (Windows, or root)")
	}
	units, complete, err := UnitsRead(context.Background(), inbox, nil)
	if err != nil || complete {
		t.Errorf("a folder that couldn't be read: complete %v, %v (%d units)", complete, err, len(units))
	}
}
