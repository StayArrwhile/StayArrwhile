package app_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestSharedReleaseGroupForTwoArtists is audit D1-4 (field notes item 136):
// a release group credited to two library artists (a collaboration) is
// listed for both, and an album's MusicBrainz id was unique across the
// library, so the second artist's add failed half-way and every refresh of
// it failed after: none of its albums got an edition, none was ever
// wanted or searched. Each artist now has its own copy of the album.
func TestSharedReleaseGroupForTwoArtists(t *testing.T) {
	t.Parallel()
	w := newMusicWorld(t, []testfakes.Release{})
	rel := func(id, title, date string) testfakes.MBRelease {
		return testfakes.MBRelease{ID: id, Title: title, Country: "XW", Date: date, Status: "Official", Label: "Pier",
			Media: []testfakes.MBMedium{{Format: "Digital Media", Tracks: harbourTracks}}}
	}
	shared := testfakes.MBGroup{ID: "00000000-0000-4000-a100-000000000777", Title: "Watch the Lighthouse", Primary: "Album", Date: "2021-08-08",
		Bg: "#123A44", Fg: "#E8B04B", Releases: []testfakes.MBRelease{rel("00000000-0000-4000-a200-000000000777", "Watch the Lighthouse", "2021-08-08")}}
	own := func(n int, title string) testfakes.MBGroup {
		return testfakes.MBGroup{ID: fmt.Sprintf("00000000-0000-4000-a100-%012d", n), Title: title, Primary: "Album", Date: "2019-01-01",
			Bg: "#123A44", Fg: "#E8B04B", Releases: []testfakes.MBRelease{rel(fmt.Sprintf("00000000-0000-4000-a200-%012d", n), title, "2019-01-01")}}
	}
	a1 := testfakes.MBArtist{ID: testfakes.ArtistMBID(701), Name: "Keeper One", Sort: "Keeper One", Type: "Person", Country: "GB", Begin: "2010",
		Groups: []testfakes.MBGroup{own(1, "First Light"), shared}}
	a2 := testfakes.MBArtist{ID: testfakes.ArtistMBID(702), Name: "Keeper Two", Sort: "Keeper Two", Type: "Person", Country: "GB", Begin: "2011",
		Groups: []testfakes.MBGroup{own(2, "Second Light"), shared}}
	w.mb.Catalog = append(append([]testfakes.MBArtist{}, testfakes.MusicCatalog...), a1, a2)

	withEditions := func(artistID float64) int {
		n := 0
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM albums WHERE artist_id = ? AND selected_release_id IS NOT NULL`, int64(artistID)).Scan(&n)
		return n
	}
	ar1 := w.addArtist(t, testfakes.ArtistMBID(701), map[string]any{"monitor": "all"})
	waitFor(t, "Keeper One's albums with editions", 20*time.Second, func() bool { return withEditions(ar1["id"].(float64)) == 2 })
	ar2 := w.addArtist(t, testfakes.ArtistMBID(702), map[string]any{"monitor": "all"})
	waitFor(t, "Keeper Two's albums with editions", 20*time.Second, func() bool { return withEditions(ar2["id"].(float64)) == 2 })
	// A refresh of either keeps both.
	w.refreshArtist(t, ar2["id"].(float64))
	w.refreshArtist(t, ar1["id"].(float64))
	if a, b := withEditions(ar1["id"].(float64)), withEditions(ar2["id"].(float64)); a != 2 || b != 2 {
		t.Fatalf("after the refreshes: Keeper One %d and Keeper Two %d albums with an edition, want 2 and 2", a, b)
	}
	var tracks int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM tracks t JOIN albums a ON a.id = t.album_id
		WHERE a.mbid = ? AND t.release_id = a.selected_release_id`, shared.ID).Scan(&tracks)
	if tracks != 2*len(harbourTracks) {
		t.Errorf("the shared album's track lists: %d tracks across both artists, want %d", tracks, 2*len(harbourTracks))
	}
	expect(t, w.c.do("GET", "/api/v1/music/artists/"+jsonNum(ar2["id"].(float64)), nil, nil), http.StatusOK)
}
