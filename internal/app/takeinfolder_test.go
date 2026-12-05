package app_test

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 148: adding an artist made its albums from MusicBrainz but never
// read the files already in its folder, so its complete albums counted as
// wanted and a search downloaded them again into the folder that held
// them (it exposed item 147). Class: every refresh of an artist, the first
// after an add from Music included, takes in what its folder holds, where
// it is; a complete album isn't wanted, a partial one stays wanted for
// its missing tracks, and nothing on disk is written. In temp folders.
func TestAddingAnArtistTakesInTheAlbumsInItsFolder(t *testing.T) {
	w := newMusicWorld(t, testfakes.AlbumReleases())
	arc := filepath.Join(w.media, "music", "The Northern Arc")
	spec := func(album string, year int, tr []testfakes.MBTrack) []testfakes.TorrentFile {
		return testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "The Northern Arc", Album: album, Year: year, Tracks: tr})
	}
	writeAlbum(t, filepath.Join(arc, "Glass Weather (2022)"), spec("Glass Weather", 2022, testfakes.GlassWeatherTracks))
	writeAlbum(t, filepath.Join(arc, "Lowland Static (2016)"), spec("Lowland Static", 2016, testfakes.NightswimmerTracks[:3])) // 3 of its 8
	complete := filepath.Join(arc, "Glass Weather (2022)")
	before := snapshot(t, complete)

	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "all", "search": true, "name": "The Northern Arc"})
	id := ar["id"].(float64)
	if p, _ := ar["path"].(string); filepath.Clean(filepath.FromSlash(p)) != filepath.Clean(arc) {
		t.Fatalf("the artist's folder is %v, want %s", ar["path"], arc)
	}
	var albums map[string]map[string]any
	waitFor(t, "the folder's albums taken in", 30*time.Second, func() bool {
		albums = albumsByTitle(w.artist(t, id))
		n, _ := albums["Lowland Static"]["trackFiles"].(float64)
		return albums["Glass Weather"]["trackFiles"] == float64(8) && n >= 3
	})
	waitFor(t, "the add's refresh and search", 30*time.Second, func() bool {
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM jobs WHERE kind IN ('refresh_artist', 'artist_search', 'album_search')
			AND status IN ('queued', 'running')`).Scan(&n)
		return n == 0
	})
	albums = albumsByTitle(w.artist(t, id))
	if gw := albums["Glass Weather"]; gw["state"] != "ondisk" || gw["trackFiles"] != float64(8) {
		t.Errorf("Glass Weather, complete in the folder: %v", gw)
	}
	got := w.qbit.Added()
	// The partial one stayed wanted, so the add's search grabbed it.
	if !slices.Contains(got, "The Northern Arc - Lowland Static (2016) [FLAC 16-44] [CD]") {
		t.Errorf("Lowland Static, 3 of 8 tracks, wasn't wanted for the rest: grabbed %v", got)
	}
	if slices.Contains(got, "The Northern Arc - Glass Weather (2022) [FLAC]") {
		t.Errorf("a complete album in the folder was downloaded again: %v", got)
	}
	if after := snapshot(t, complete); after != before {
		t.Fatalf("taking in wrote to the complete album's folder:\nbefore %s\nafter  %s", before, after)
	}
}
