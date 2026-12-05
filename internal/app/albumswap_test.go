package app_test

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestAnAlbumWhoseTracksSwappedNamesKeepsEveryNewFile is item 182.3, the
// same for albums: after an edition switch renumbers tracks, with a
// title-less music pattern, track 1's new name is track 2's old file. The
// import put the new track 1 there, then track 2's step moved its old
// path aside, by then the new track 1.
func TestAnAlbumWhoseTracksSwappedNamesKeepsEveryNewFile(t *testing.T) {
	w := newMusicWorld(t, testfakes.AlbumReleases())
	t.Parallel()
	mediaSettings(t, w.filmWorld, map[string]any{"musicPattern": "{Artist}/{Album} ({Year})/{track:00}"})
	ar := w.addArtist(t, testfakes.ArtistMBID(2), map[string]any{"search": false})
	ar = w.waitArtistReady(t, ar["id"].(float64), 20*time.Second)
	bright := albumsByTitle(ar)["Brightwater"]
	albumID := int64(bright["id"].(float64))
	db := w.h.app.DB.SQL
	var t1, t2 int64
	if err := db.QueryRow(`SELECT t.id FROM tracks t JOIN albums a ON a.id = t.album_id WHERE a.id = ? AND t.release_id = a.selected_release_id AND t.position = 1`, albumID).Scan(&t1); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT t.id FROM tracks t JOIN albums a ON a.id = t.album_id WHERE a.id = ? AND t.release_id = a.selected_release_id AND t.position = 2`, albumID).Scan(&t2); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(filepath.FromSlash(ar["path"].(string)), "Brightwater (2026)")
	// As after a renumbering: track 1 holds 02.flac, track 2 holds 01.flac.
	for _, x := range []struct {
		track int64
		name  string
	}{{t1, "02.flac"}, {t2, "01.flac"}} {
		p := filepath.Join(folder, x.name)
		placeHeld(t, w.filmWorld, p, "old "+x.name, "track", albumID, `UPDATE tracks SET file_id = ? WHERE id = ?`, x.track)
		if _, err := db.Exec(`UPDATE media_files SET quality_id = 4 WHERE path = ?`, filepath.ToSlash(p)); err != nil {
			t.Fatal(err)
		}
	}
	expect(t, w.c.do("POST", "/api/v1/music/albums/"+jsonNum(bright["id"].(float64))+"/search", nil, nil), http.StatusAccepted)
	var status string
	waitFor(t, "the album import", 30*time.Second, func() bool {
		_ = db.QueryRow(`SELECT status FROM downloads WHERE item_kind = 'album'`).Scan(&status)
		return status == "imported" || status == "blocked" || status == "failed"
	})
	if status != "imported" {
		t.Fatalf("the album import: %s", status)
	}
	keepsItsNewFile(t, w.filmWorld, "track", `SELECT 'track ' || t.position, mf.path, mf.size FROM tracks t JOIN media_files mf ON mf.id = t.file_id
		WHERE t.id IN (?, ?)`, []any{t1, t2})
}
