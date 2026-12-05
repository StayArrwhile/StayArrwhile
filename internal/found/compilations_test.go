package found

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/metadata/musicbrainz"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// A Various Artists folder's compilations (item 161): each folder is one,
// disc folders of one name ("… Disc 1", "… CD2", "… (Disk 3)") are one
// album's discs, a compilation's own disc folders stay inside it, and
// tracks sitting in the folder itself are counted, never guessed at. In
// temp folders.
func TestCompilationsIn(t *testing.T) {
	va := filepath.Join(t.TempDir(), "Various Artists")
	comp := func(album string, tr []testfakes.MBTrack, folder string) testfakes.AlbumSpec {
		return testfakes.AlbumSpec{Artist: "Various Artists", Album: album, Year: 2013, Tracks: tr, Folder: folder}
	}
	writeTracks(t, filepath.Join(va, "Harbour Lights - Songs of the Coast"), comp("Harbour Lights: Songs of the Coast", testfakes.HarbourLightsTracks, ""))
	writeTracks(t, filepath.Join(va, "Tidal Hits Vol. 7 Disc 1"), comp("Tidal Hits Vol. 7", testfakes.TidalHitsTracks[:6], ""))
	writeTracks(t, filepath.Join(va, "Tidal Hits Vol. 7 Disc 2"), comp("Tidal Hits Vol. 7", testfakes.TidalHitsTracks[6:], ""))
	writeTracks(t, filepath.Join(va, "Kitchen Radio 2014 (CD1)"), comp("Kitchen Radio 2014", testfakes.KitchenRadioTracks[:3], ""))
	writeTracks(t, filepath.Join(va, "Kitchen Radio 2014 [Disk 2]"), comp("Kitchen Radio 2014", testfakes.KitchenRadioTracks[3:], ""))
	writeTracks(t, filepath.Join(va, "Lantern Season (Original Soundtrack)"), comp("Lantern Season (Original Soundtrack)", testfakes.LanternSeasonTracks[:5], "CD1"))
	writeTracks(t, filepath.Join(va, "Lantern Season (Original Soundtrack)"), comp("Lantern Season (Original Soundtrack)", testfakes.LanternSeasonTracks[5:], "CD2"))
	writeTracks(t, va, comp("Stray", testfakes.KitchenRadioTracks[:2], ""))
	if err := os.MkdirAll(filepath.Join(va, "Artwork"), 0o755); err != nil {
		t.Fatal(err)
	}

	units, loose := compilationsIn(va)
	if loose != 2 {
		t.Errorf("loose tracks: %d, want 2", loose)
	}
	want := map[string]struct{ dirs, files int }{
		"Harbour Lights - Songs of the Coast":  {1, 10},
		"Kitchen Radio 2014":                   {2, 6},
		"Lantern Season (Original Soundtrack)": {1, 9},
		"Tidal Hits Vol. 7":                    {2, 11},
	}
	if len(units) != len(want) {
		t.Fatalf("compilations: %+v", units)
	}
	for _, u := range units {
		w, ok := want[u.name]
		if !ok || len(u.dirs) != w.dirs || len(u.files) != w.files {
			t.Errorf("%q: %d folders, %d files; want %+v", u.name, len(u.dirs), len(u.files), w)
		}
	}
	// Known once any of its files is the library's.
	have := map[string]bool{key(units[0].files[3].path): true}
	if l := left(units, have); len(l) != 3 || l[0].name == units[0].name {
		t.Errorf("left: %+v", l)
	}

	for name, ok := range map[string]bool{"Various Artists": true, "VA": true, "various": true, "V.A.": true,
		"Various Artists of the North": false, "The Northern Arc": false} {
		if isCompilationsFolder(name) != ok {
			t.Errorf("isCompilationsFolder(%q) = %v", name, !ok)
		}
	}
}

// fitsRelease: as many tracks, and the lengths agree within 5 seconds in
// any order; a length the reader couldn't tell doesn't count against it.
func TestFitsRelease(t *testing.T) {
	rel := musicbrainz.Release{Media: []musicbrainz.Medium{
		{TrackCount: 2, Tracks: []musicbrainz.Track{{Length: 180_000}, {Length: 240_000}}},
		{TrackCount: 1, Tracks: []musicbrainz.Track{{Length: 200_000}}},
	}}
	for _, tc := range []struct {
		lengths []int64
		want    bool
	}{
		{[]int64{240_000, 180_000, 200_000}, true},
		{[]int64{243_000, 178_500, 201_000}, true},
		{[]int64{0, 180_000, 200_000}, true},
		{[]int64{180_000, 240_000}, false},
		{[]int64{180_000, 240_000, 200_000, 100_000}, false},
		{[]int64{180_000, 240_000, 260_000}, false},
		{[]int64{0, 0, 600_000}, false},
		{[]int64{0, 0, 0}, true},
		{[]int64{200_000, 0, 240_000}, true},
	} {
		if got := fitsRelease(rel, tc.lengths); got != tc.want {
			t.Errorf("fitsRelease(%v) = %v, want %v", tc.lengths, got, tc.want)
		}
	}
}

// The row's note keeps an add's reasons while the same compilations are
// left, and loses them when what is left changes.
func TestCompilationsNote(t *testing.T) {
	left := []leftover{{"Kitchen Radio 2014", "2 compilations called “Kitchen Radio 2014” on MusicBrainz have these 6 tracks, so which one isn't sure"},
		{"Mystery Mixtape", "MusicBrainz has no compilation called “Mystery Mixtape”"}}
	note := compilationsNote(left, 1)
	names := []leftover{{name: "Kitchen Radio 2014"}, {name: "Mystery Mixtape"}}
	if !sameLeftovers(note, names, 1) {
		t.Errorf("the same two and one loose track: keep %q", note)
	}
	if sameLeftovers(note, names[:1], 1) || sameLeftovers(note, names, 0) || sameLeftovers(note, append(names, leftover{name: "Other"}), 1) {
		t.Errorf("what is left changed: the note should be read again")
	}
}
