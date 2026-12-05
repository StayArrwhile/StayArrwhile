package library

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// Field notes item 93: an album with files keeps the edition its files
// complete; a refresh never moves it to one with tracks it lacks.
func TestFitRelease(t *testing.T) {
	ed := func(id, n int64, country, formats, dis string) dbgen.AlbumRelease {
		return dbgen.AlbumRelease{ID: id, Status: "Official", Country: country, Formats: formats, Disambiguation: dis, TrackCount: n, Date: "2020-12-11"}
	}
	// evermore on the owner's install: the 15-track JP digital edition fits
	// the files, the worldwide 17-track deluxe wins SelectRelease.
	std := ed(779, 15, "JP", "Digital Media", "explicit")
	deluxe := ed(813, 17, "XW", "Digital Media", "")
	cd := ed(788, 17, "GB", "CD", "")
	anthology := ed(1062, 31, "", "Digital Media", "clean")
	tracksOf := func(rs ...dbgen.AlbumRelease) map[int64][]dbgen.Track {
		out := map[int64][]dbgen.Track{}
		for _, r := range rs {
			for n := int64(1); n <= r.TrackCount; n++ {
				out[r.ID] = append(out[r.ID], dbgen.Track{ReleaseID: r.ID, Disc: 1, Number: n})
			}
		}
		return out
	}
	files := func(n int64) map[trackKey]int64 {
		out := map[trackKey]int64{}
		for i := int64(1); i <= n; i++ {
			out[trackKey{1, i}] = 1000 + i
		}
		return out
	}
	id := func(n int64) *int64 { return &n }
	rels := []dbgen.AlbumRelease{std, deluxe, cd, anthology}
	tracks := tracksOf(rels...)
	if got := SelectRelease(rels, "2020-12-11", "GB"); got.TrackCount != 17 {
		t.Fatalf("the fixture should make SelectRelease pick a 17-track edition, got %d", got.TrackCount)
	}
	cases := []struct {
		name    string
		have    map[trackKey]int64
		current *int64
		want    int64
	}{
		{"complete on its edition: kept", files(15), id(std.ID), std.ID},
		{"flipped to the deluxe, the files complete the standard: back to it", files(15), id(deluxe.ID), std.ID},
		{"31 files on a 17-track edition: the edition that holds them all", files(31), id(cd.ID), anthology.ID},
		{"only partly on disk: the edition stays", files(9), id(deluxe.ID), deluxe.ID},
		{"no edition yet, files complete one", files(15), nil, std.ID},
		{"no edition yet, nothing complete: SelectRelease's pick", files(3), nil, cd.ID},
	}
	for _, c := range cases {
		if got := FitRelease(rels, tracks, c.have, c.current, "2020-12-11", "GB"); got.ID != c.want {
			t.Errorf("%s: release %d (%d tracks), want %d", c.name, got.ID, got.TrackCount, c.want)
		}
	}
}

func TestNumberOfFile(t *testing.T) {
	cases := []struct {
		path      string
		disc, num int64
		ok        bool
	}{
		{"/media/Music/Taylor Swift/evermore (2020)/03 - gold rush.mp3", 1, 3, true},
		{"/media/Music/A/B (2024)/Disc 2/07 - Seven.flac", 2, 7, true},
		{`C:\Music\A\B (2024)\CD2\07 - Seven.flac`, 2, 7, true},
		{"/media/Music/A/B/2-11 Eleven.flac", 2, 11, true},
		{"/media/Music/A/B/cover.jpg", 0, 0, false},
		// Lidarr's stock names (audit R4-5).
		{"/music/Moth & Lantern/Moth & Lantern (2026)/Moth & Lantern - Moth & Lantern - 07 - Paper Boats.flac", 1, 7, true},
		{"/music/Moth & Lantern/Moth & Lantern (2026)/Moth & Lantern - 07 - Paper Boats.flac", 1, 7, true},
		{"/music/A/B (2024)/A - B - 2-11 - Eleven.flac", 2, 11, true},
		{"/music/A/B (2024)/Disc 2/A - B - 05 - Five.flac", 2, 5, true},
		{"/music/A/Live 1999/A - Live 1999 - 03 - Three.flac", 1, 3, true},
		{"/music/A/B/A - B - Title.flac", 0, 0, false},
		// A compilation's discs as folders side by side (item 161).
		{"/music/Various Artists/Tidal Hits Vol. 7 Disc 2/03 - Three.flac", 2, 3, true},
		{"/music/Various Artists/Tidal Hits Vol. 7 (CD2)/03 - Three.flac", 2, 3, true},
		{"/music/Various Artists/Tidal Hits Vol. 7 [Disk 3]/03 - Three.flac", 3, 3, true},
		{"/music/A/Discovery 2/03 - Three.flac", 1, 3, true},
		{"/music/A/ABCD2/03 - Three.flac", 1, 3, true},
	}
	for _, c := range cases {
		disc, num, ok := numberOfFile(c.path)
		if disc != c.disc || num != c.num || ok != c.ok {
			t.Errorf("%s: disc %d, number %d, %v; want %d, %d, %v", c.path, disc, num, ok, c.disc, c.num, c.ok)
		}
	}
}
