package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// grabAlbumRelease grabs the album's release called title by hand.
func grabAlbumRelease(t *testing.T, w *musicWorld, albumID float64, title string) {
	t.Helper()
	id := jsonNum(albumID)
	var res map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/albums/"+id+"/releases", nil, &res), http.StatusOK)
	for _, d := range res["decisions"].([]any) {
		c := d.(map[string]any)["candidate"].(map[string]any)
		if c["title"] == title {
			expect(t, w.c.do("POST", "/api/v1/music/albums/"+id+"/releases/grab", map[string]any{"guid": c["guid"]}, nil), http.StatusCreated)
			return
		}
	}
	t.Fatalf("no release %q", title)
}

// TestEditionSwitchReplacesTheOldFiles is audit R4-4 (field notes item
// 128): an album on disk as MP3 on its 10-track edition was upgraded by a
// FLAC release of the 12-track deluxe. The import switched the edition,
// which moved the MP3s onto the deluxe's tracks, but worked from the track
// rows read before the switch: the MP3s were neither recycled nor
// forgotten, so both versions stayed in the folder.
func TestEditionSwitchReplacesTheOldFiles(t *testing.T) {
	var mp3s []testfakes.TorrentFile
	for i, tr := range harbourTracks {
		data := testfakes.MP3(testfakes.MP3Spec{Kbps: 320, DurationMs: tr.TrackMs(), Tags: []testfakes.AudioTag{
			{Key: "TIT2", Value: tr.Title}, {Key: "TPE1", Value: "Saltmarsh Choir"}, {Key: "TPE2", Value: "Saltmarsh Choir"},
			{Key: "TALB", Value: "Harbour Lights"}, {Key: "TRCK", Value: fmt.Sprintf("%d/%d", i+1, len(harbourTracks))}}})
		mp3s = append(mp3s, testfakes.TorrentFile{Path: fmt.Sprintf("%02d - %s.mp3", i+1, tr.Title), Size: int64(len(data)), Content: data})
	}
	deluxe := append(append([]testfakes.MBTrack{}, harbourTracks...),
		testfakes.MBTrack{Title: "Breakwater (demo)", Len: "3:30"}, testfakes.MBTrack{Title: "Harbour Lights (live)", Len: "6:51"})
	mp3Title := "Saltmarsh Choir - Harbour Lights (2025) [MP3 320]"
	flacTitle := "Saltmarsh Choir - Harbour Lights (2025) [FLAC]"
	w := newMusicWorld(t, []testfakes.Release{
		{Title: mp3Title, Size: 100 << 20, Age: 300 * time.Hour, Seeders: 20, Category: 3010, Files: mp3s},
		{Title: flacTitle, Size: 400 << 20, Age: 200 * time.Hour, Seeders: 20, Category: 3040,
			Files: testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Saltmarsh Choir", Album: "Harbour Lights", Year: 2025, Tracks: deluxe})},
	})
	w.mb.Catalog = harbourCatalog()
	var anyMusic int64
	if err := w.h.app.DB.SQL.QueryRow(`SELECT id FROM quality_profiles WHERE name = 'Any music'`).Scan(&anyMusic); err != nil {
		t.Fatal(err)
	}
	ar := w.addArtist(t, testfakes.ArtistMBID(93), map[string]any{"monitor": "none", "profileId": anyMusic})
	artistID := ar["id"].(float64)
	var albumID float64
	waitFor(t, "Harbour Lights' tracks", 20*time.Second, func() bool {
		al := albumsByTitle(w.artist(t, artistID))["Harbour Lights"]
		if al == nil || al["tracks"] == nil || al["tracks"].(float64) == 0 {
			return false
		}
		albumID = al["id"].(float64)
		return true
	})

	grabAlbumRelease(t, w, albumID, mp3Title)
	waitFor(t, "the MP3s imported", 30*time.Second, func() bool {
		al := albumsByTitle(w.artist(t, artistID))["Harbour Lights"]
		return al["trackFiles"] == float64(10) && al["tracks"] == float64(10)
	})
	grabAlbumRelease(t, w, albumID, flacTitle)
	var status string
	waitFor(t, "the FLAC import", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status FROM downloads WHERE item_kind = 'album' ORDER BY id DESC LIMIT 1`).Scan(&status)
		return status == "imported" || status == "blocked"
	})
	if status != "imported" {
		t.Fatalf("the FLAC import didn't go through: %s", status)
	}
	mp3Left := 0
	_ = filepath.WalkDir(filepath.Join(w.media, "music", "Saltmarsh Choir"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".mp3") {
			mp3Left++
		}
		return nil
	})
	var rows int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM media_files WHERE kind = 'track' AND item_id = ?`, int64(albumID)).Scan(&rows)
	if mp3Left != 0 || rows != len(deluxe) {
		t.Fatalf("after the upgrade onto the 12-track edition: %d MP3s still in the album folder, %d file records (want 0 and %d)", mp3Left, rows, len(deluxe))
	}
}

// TestImportAnywayWithNoMatchSaysSo is audit R4-8 (field notes item 128):
// "Import the matches anyway" on an album download whose files match no
// track at all (a single-file rip) crashed the import five times and left
// a raw runtime error. It now says plainly there is nothing to import.
func TestImportAnywayWithNoMatchSaysSo(t *testing.T) {
	img := testfakes.FLAC(testfakes.FLACSpec{DurationMs: 33 * 60 * 1000, Tags: []testfakes.AudioTag{
		{Key: "TITLE", Value: "Lowland Static"}, {Key: "ARTIST", Value: "The Northern Arc"}, {Key: "ALBUM", Value: "Lowland Static"}}})
	title := "The Northern Arc - Lowland Static (2016) [FLAC]"
	w := newMusicWorld(t, []testfakes.Release{{Title: title, Size: 290 << 20, Age: 4000 * time.Hour, Seeders: 12, Category: 3040,
		Files: []testfakes.TorrentFile{{Path: "The Northern Arc - Lowland Static.flac", Size: int64(len(img)), Content: img}}}})
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "none"})
	ar = w.waitArtistReady(t, ar["id"].(float64), 15*time.Second)
	grabAlbumRelease(t, w, albumsByTitle(ar)["Lowland Static"]["id"].(float64), title)
	var id int64
	var blocked string
	waitFor(t, "the import to wait in Needs you", 20*time.Second, func() bool {
		var status string
		_ = w.h.app.DB.SQL.QueryRow(`SELECT id, status, blocked_json FROM downloads WHERE item_kind = 'album'`).Scan(&id, &status, &blocked)
		return status == "blocked"
	})
	if !strings.Contains(blocked, `"import_anyway"`) {
		t.Fatalf("expected a card offering Import anyway: %s", blocked)
	}
	expect(t, w.c.do("POST", "/api/v1/queue/"+jsonNum(float64(id))+"/resolve", map[string]any{"action": "import_anyway"}, nil), http.StatusAccepted)
	job := lastJob(t, w.filmWorld, "import")
	waitFor(t, "the forced import to be decided", 20*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT blocked_json FROM downloads WHERE id = ?`, id).Scan(&blocked)
		return strings.Contains(blocked, `"no_match"`)
	})
	if msg, _ := job["message"].(string); strings.Contains(msg, "crashed") {
		t.Fatalf("the import crashed: %s", msg)
	}
}
