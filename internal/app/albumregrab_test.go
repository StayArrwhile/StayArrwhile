package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 93: two albums already complete on disk were grabbed
// again. The owner's *evermore* fits a 15-track edition, but MusicBrainz
// lists more 17-track deluxe editions, so the "best" edition by the
// numbers is a 17-track one. The import switched the album to the edition
// that fits the files without pinning it, the next metadata refresh picked
// the 17-track edition again, two tracks read as missing, and the missing
// search grabbed the whole album again.
//
// Harbour Lights mirrors that: its files fit the 10-track Japanese digital
// edition, and two 12-track editions (worldwide digital, GB CD) win
// SelectRelease.

var harbourTracks = []testfakes.MBTrack{
	{Title: "Breakwater", Len: "3:41"}, {Title: "Fog Signal", Len: "4:02"}, {Title: "Night Ferry", Len: "4:37"},
	{Title: "Pilot Light", Len: "3:18"}, {Title: "The Harbour Master", Len: "5:06"}, {Title: "Mooring", Len: "3:55"},
	{Title: "Lamp Room", Len: "4:12"}, {Title: "Slack Water", Len: "3:27"}, {Title: "Cargo of Bells", Len: "4:49"},
	{Title: "Harbour Lights", Len: "6:20"},
}

func harbourCatalog() []testfakes.MBArtist {
	deluxe := append(append([]testfakes.MBTrack{}, harbourTracks...),
		testfakes.MBTrack{Title: "Breakwater (demo)", Len: "3:30"}, testfakes.MBTrack{Title: "Harbour Lights (live)", Len: "6:51"})
	digital := func(id, country, dis, date string, ts []testfakes.MBTrack) testfakes.MBRelease {
		return testfakes.MBRelease{ID: id, Title: "Harbour Lights", Country: country, Disambiguation: dis, Date: date, Status: "Official",
			Label: "Pier Records", Media: []testfakes.MBMedium{{Format: "Digital Media", Tracks: ts}}}
	}
	cd := digital("00000000-0000-4000-a000-000000093003", "GB", "", "2025-11-07", deluxe)
	cd.Media[0].Format = "CD"
	artist := testfakes.MBArtist{ID: testfakes.ArtistMBID(93), Name: "Saltmarsh Choir", Sort: "Saltmarsh Choir", Type: "Group", Country: "GB",
		Begin: "2015", Genres: []string{"folk"}, Groups: []testfakes.MBGroup{{
			ID: testfakes.GroupMBID(9301), Title: "Harbour Lights", Primary: "Album", Date: "2025-05-02", Bg: "#123A44", Fg: "#E8B04B",
			Releases: []testfakes.MBRelease{
				digital("00000000-0000-4000-a000-000000093001", "JP", "explicit", "2025-05-02", harbourTracks),
				digital("00000000-0000-4000-a000-000000093002", "XW", "", "2025-11-07", deluxe),
				cd,
			},
		}}}
	return append(append([]testfakes.MBArtist{}, testfakes.MusicCatalog...), artist)
}

const harbourRelease = "Saltmarsh Choir - Harbour Lights (2025) [FLAC 16-44]"

// newHarbourWorld adds Saltmarsh Choir with a search and waits until
// Harbour Lights has been grabbed and imported, 10 of 10 tracks.
func newHarbourWorld(t *testing.T) (w *musicWorld, artistID float64, albumID float64) {
	t.Helper()
	w = newMusicWorld(t, []testfakes.Release{{Title: harbourRelease, Size: 300 << 20, Age: 200 * time.Hour, Seeders: 20, Category: 3040,
		Files: testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Saltmarsh Choir", Album: "Harbour Lights", Year: 2025, Tracks: harbourTracks})}})
	w.mb.Catalog = harbourCatalog()
	ar := w.addArtist(t, testfakes.ArtistMBID(93), map[string]any{"search": true})
	artistID = ar["id"].(float64)
	var al map[string]any
	waitFor(t, "Harbour Lights imported", 30*time.Second, func() bool {
		al = albumsByTitle(w.artist(t, artistID))["Harbour Lights"]
		return al != nil && al["state"] == "ondisk"
	})
	if al["tracks"] != float64(10) || al["trackFiles"] != float64(10) {
		t.Fatalf("after the import: %v of %v tracks on disk (want 10 of 10: the files fit the 10-track edition)", al["trackFiles"], al["tracks"])
	}
	return w, artistID, al["id"].(float64)
}

// grabsOf counts the album's grabs in History.
func grabsOf(t *testing.T, w *musicWorld, albumID float64) int {
	t.Helper()
	var page struct {
		Items []map[string]any `json:"items"`
	}
	expect(t, w.c.do("GET", "/api/v1/history?itemKind=album&itemId="+jsonNum(albumID)+"&event=grabbed", nil, &page), http.StatusOK)
	return len(page.Items)
}

func (w *musicWorld) refreshArtist(t *testing.T, artistID float64) {
	t.Helper()
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/music/artists/"+jsonNum(artistID)+"/refresh", nil, &job), http.StatusAccepted)
	waitJob(t, w.c, job)
}

func wantedAlbumTitles(t *testing.T, w *musicWorld) []string {
	t.Helper()
	var wanted []map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/albums/wanted", nil, &wanted), http.StatusOK)
	var out []string
	for _, a := range wanted {
		out = append(out, a["title"].(string))
	}
	return out
}

// TestCompleteAlbumKeepsItsEditionAfterRefresh is item 93's loop: import,
// refresh, missing search. The album stays complete and isn't grabbed again.
func TestCompleteAlbumKeepsItsEditionAfterRefresh(t *testing.T) {
	w, artistID, albumID := newHarbourWorld(t)
	if n := grabsOf(t, w, albumID); n != 1 {
		t.Fatalf("%d grabs before the refresh, want 1", n)
	}
	w.refreshArtist(t, artistID)
	al := albumsByTitle(w.artist(t, artistID))["Harbour Lights"]
	if al["state"] != "ondisk" || al["tracks"] != float64(10) || al["trackFiles"] != float64(10) {
		t.Errorf("after the refresh: state %v, %v of %v tracks (the refresh switched a complete album's edition)", al["state"], al["trackFiles"], al["tracks"])
	}
	for _, title := range wantedAlbumTitles(t, w) {
		if title == "Harbour Lights" {
			t.Errorf("Harbour Lights is wanted again after the refresh")
		}
	}
	job := w.runJob(t, "missing_search")
	if n := grabsOf(t, w, albumID); n != 1 {
		t.Errorf("%d grabs after the missing search, want 1 (%v)", n, job["message"])
	}
	if v := w.mb.Violations(); v != 0 {
		t.Errorf("%d MusicBrainz requests broke the limit", v)
	}
}

// TestFlippedAlbumIsNotGrabbedAndRefits is the state v0.4.0 left on the
// owner's install: a complete album switched by a refresh to an edition
// its files don't complete. The missing search and an RSS or automatic
// search must not grab it again (the files complete an edition at that
// quality), the manual search says why, and the next refresh moves it
// back to an edition the files fit.
func TestFlippedAlbumIsNotGrabbedAndRefits(t *testing.T) {
	w, artistID, albumID := newHarbourWorld(t)
	// As v0.4.0's refresh did: the 12-track edition, unpinned, with the
	// files moved onto its tracks by disc and number.
	db := w.h.app.DB.SQL
	var deluxe int64
	if err := db.QueryRow(`SELECT id FROM album_releases WHERE album_id = ? AND track_count = 12 ORDER BY id LIMIT 1`, int64(albumID)).Scan(&deluxe); err != nil {
		t.Fatal(err)
	}
	flip := func() {
		t.Helper()
		if _, err := db.Exec(`UPDATE tracks SET file_id = (SELECT o.file_id FROM tracks o JOIN albums al ON al.id = o.album_id
				WHERE o.release_id = al.selected_release_id AND o.disc = tracks.disc AND o.number = tracks.number)
			WHERE release_id = ?`, deluxe); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE tracks SET file_id = NULL WHERE album_id = ? AND release_id <> ?`, int64(albumID), deluxe); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE albums SET selected_release_id = ?, release_locked = 0 WHERE id = ?`, deluxe, int64(albumID)); err != nil {
			t.Fatal(err)
		}
		al := albumsByTitle(w.artist(t, artistID))["Harbour Lights"]
		if al["tracks"] != float64(12) || al["trackFiles"] != float64(10) {
			t.Fatalf("flipped: %v of %v tracks", al["trackFiles"], al["tracks"])
		}
	}
	flip()

	// Search now, with the album still on the 12-track edition: the
	// decision engine counts the complete 10-track edition as on disk.
	var job2 map[string]any
	expect(t, w.c.do("POST", "/api/v1/music/albums/"+jsonNum(albumID)+"/search", nil, &job2), http.StatusAccepted)
	job2 = waitJob(t, w.c, job2)
	if n := grabsOf(t, w, albumID); n != 1 {
		t.Errorf("%d grabs after Search now, want 1 (%v)", n, job2["message"])
	}
	var res struct {
		Decisions []struct {
			Candidate struct {
				Title string `json:"title"`
			} `json:"candidate"`
			Rejections []struct {
				Message string `json:"message"`
			} `json:"rejections"`
		} `json:"decisions"`
	}
	expect(t, w.c.do("GET", "/api/v1/music/albums/"+jsonNum(albumID)+"/releases", nil, &res), http.StatusOK)
	for _, d := range res.Decisions {
		if d.Candidate.Title != harbourRelease {
			continue
		}
		var why []string
		for _, r := range d.Rejections {
			why = append(why, r.Message)
		}
		t.Logf("the verdict for the same release: %s", strings.Join(why, " · "))
		if !strings.Contains(strings.Join(why, " · "), "FLAC") {
			t.Errorf("the manual search's verdict for the same release: %v (want a plain reason naming the FLAC files on disk)", why)
		}
	}

	// The missing search puts the album back on the edition its files
	// complete, and searches nothing for it.
	job := w.runJob(t, "missing_search")
	if n := grabsOf(t, w, albumID); n != 1 {
		t.Errorf("%d grabs after the missing search, want 1: the files already complete the 10-track edition (%v)", n, job["message"])
	}
	if msg, _ := job["message"].(string); strings.Contains(msg, "wanted albums") {
		t.Errorf("missing search %q: the album shouldn't count as searched", msg)
	}
	if al := albumsByTitle(w.artist(t, artistID))["Harbour Lights"]; al["state"] != "ondisk" || al["tracks"] != float64(10) {
		t.Errorf("after the missing search: state %v, %v of %v tracks", al["state"], al["trackFiles"], al["tracks"])
	}

	// And so does the next refresh.
	flip()
	w.refreshArtist(t, artistID)
	al := albumsByTitle(w.artist(t, artistID))["Harbour Lights"]
	if al["state"] != "ondisk" || al["tracks"] != float64(10) || al["trackFiles"] != float64(10) {
		t.Errorf("after the refresh: state %v, %v of %v tracks (want the edition the files complete)", al["state"], al["trackFiles"], al["tracks"])
	}
	for _, title := range wantedAlbumTitles(t, w) {
		if title == "Harbour Lights" {
			t.Errorf("Harbour Lights is still wanted after the refresh")
		}
	}
}

// TestPinnedEditionIsStillWanted: an edition the owner picked stays theirs.
// With the 12-track edition pinned, the two tracks the files lack are
// wanted, and the refresh doesn't move the album back.
func TestPinnedEditionIsStillWanted(t *testing.T) {
	w, artistID, albumID := newHarbourWorld(t)
	var detail struct {
		Releases []struct {
			ID     int64 `json:"id"`
			Tracks int   `json:"tracks"`
		} `json:"releases"`
	}
	expect(t, w.c.do("GET", "/api/v1/music/albums/"+jsonNum(albumID), nil, &detail), http.StatusOK)
	var deluxe int64
	for _, r := range detail.Releases {
		if r.Tracks == 12 && deluxe == 0 {
			deluxe = r.ID
		}
	}
	expect(t, w.c.do("PUT", "/api/v1/music/albums/"+jsonNum(albumID), map[string]any{"releaseId": deluxe}, nil), http.StatusOK)
	w.refreshArtist(t, artistID)
	al := albumsByTitle(w.artist(t, artistID))["Harbour Lights"]
	if al["tracks"] != float64(12) || al["trackFiles"] != float64(10) {
		t.Errorf("pinned 12-track edition after the refresh: %v of %v tracks", al["trackFiles"], al["tracks"])
	}
	found := false
	for _, title := range wantedAlbumTitles(t, w) {
		found = found || title == "Harbour Lights"
	}
	if !found {
		t.Errorf("the pinned edition's two missing tracks aren't wanted")
	}
}

// TestSubtitleSearchSkipsTrackFiles is field notes item 91: on the owner's
// install the two album imports of item 93 queued subtitle searches for
// their 31 and 15 track files, and each ended "episode for file 2463: sql:
// no rows in result set · … and 26 more": the search took every file that
// isn't a film for an episode. Imports now hand only films and episodes to
// the subtitle search, and a search given other files (or an episode file
// no episode holds) says so in one plain line.
func TestSubtitleSearchSkipsTrackFiles(t *testing.T) {
	w, _, albumID := newHarbourWorld(t)
	ctx := context.Background()
	ids := int64s(t, w.h.app.DB, `SELECT id FROM media_files WHERE kind = 'track' AND item_id = ?`, int64(albumID))
	if len(ids) != 10 {
		t.Fatalf("%d track files", len(ids))
	}
	// An episode file no episode holds (a series removed under it, say).
	res, err := w.h.app.DB.SQL.ExecContext(ctx, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added)
		VALUES ('episode', 999, '/media/tv/Gone (2020)/Season 01/Gone - S01E01.mkv', 1000, 0, 0)`)
	if err != nil {
		t.Fatal(err)
	}
	orphan, _ := res.LastInsertId()

	// As v0.4.0's import handed them over.
	v, _, err := w.h.app.Jobs.Enqueue(ctx, "subtitle_search", map[string]any{"mediaFileIds": append(ids, orphan), "reason": "import"}, jobs.EnqueueOptions{})
	if err != nil {
		t.Fatal(err)
	}
	job := waitJob(t, w.c, map[string]any{"id": float64(v.ID)})
	msg, _ := job["message"].(string)
	if msg != "0 downloaded · 1 file isn't matched to an episode yet, skipped · 10 music files skipped (no subtitles for music)" {
		t.Errorf("summary %q", msg)
	}
	if strings.Contains(msg, "sql") {
		t.Errorf("a raw database error in the summary: %q", msg)
	}
	// And the album's own import queued no subtitle search at all.
	var list []map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/jobs?limit=200", nil, &list), http.StatusOK)
	for _, j := range list {
		if j["kind"] == "subtitle_search" && int64(j["id"].(float64)) != v.ID {
			t.Errorf("the album's import queued a subtitle search: %v", j["message"])
		}
	}
}
