package app_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestInterruptedAlbumImportRecordsWhatItPlaced is audit R4-6 (field notes
// item 128): a usenet album import moves its files one by one, and only
// recorded them after the last. When the share dropped on track 7, tracks
// 1 to 6 were in the library and gone from the download folder, with no
// record: never adopted, the album read as missing and was grabbed again.
// The tracks already placed are now recorded when an import stops.
func TestInterruptedAlbumImportRecordsWhatItPlaced(t *testing.T) {
	var moved atomic.Int32
	mb := testfakes.NewMusicBrainz()
	t.Cleanup(mb.Close)
	caa := testfakes.NewCoverArt()
	t.Cleanup(caa.Close)
	sw := newSeriesWorldWith(t, nil, func(o *app.Options) {
		o.MusicBrainzURL = mb.URL
		o.CoverArtURL = caa.URL
		o.Rename = func(from, to string) error {
			// The share drops as the 7th track moves into place.
			if strings.HasSuffix(filepath.Base(from), ".partial") && strings.Contains(filepath.ToSlash(to), "/music/") {
				if moved.Add(1) == 7 {
					return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EIO}
				}
			}
			return os.Rename(from, to)
		}
	})
	w := &musicWorld{seriesWorld: sw, mb: mb, caa: caa}
	w.mb.Catalog = harbourCatalog()
	title := "Saltmarsh Choir - Harbour Lights (2025) [FLAC]"
	nzb := testfakes.NewIndexer(false, "ixkey-newznab", []testfakes.Release{{Title: title, Size: 300 << 20, Age: 200 * time.Hour, Grabs: 30, Category: 3040}})
	t.Cleanup(nzb.Close)
	sab := testfakes.NewSAB("sab-api-key-1234", filepath.Join(w.downloads, "complete"))
	t.Cleanup(sab.Close)
	sab.Files[title] = testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Saltmarsh Choir", Album: "Harbour Lights", Year: 2025, Tracks: harbourTracks})
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": "Harbour", "kind": "newznab", "url": nzb.URL, "apiKey": "ixkey-newznab",
		"priority": 10, "enabled": true, "enableRss": false, "enableSearch": true}, nil), http.StatusCreated)
	u, _ := url.Parse(sab.URL)
	port, _ := strconv.Atoi(u.Port())
	expect(t, w.c.do("POST", "/api/v1/clients", map[string]any{"kind": "sabnzbd", "name": "SABnzbd", "host": u.Hostname(), "port": port,
		"secret": "sab-api-key-1234", "category": "stayarr-films", "enabled": true, "removeCompleted": false}, nil), http.StatusCreated)
	ar := w.addArtist(t, testfakes.ArtistMBID(93), map[string]any{"monitor": "none"})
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
	grabAlbumRelease(t, w, albumID, title)
	var status string
	waitFor(t, "the import to stop at track 7", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status FROM downloads WHERE item_kind = 'album'`).Scan(&status)
		return status == "blocked"
	})
	var rows, linked int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM media_files WHERE kind = 'track' AND item_id = ?`, int64(albumID)).Scan(&rows)
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM tracks WHERE album_id = ? AND file_id IS NOT NULL`, int64(albumID)).Scan(&linked)
	if rows != 6 || linked != 6 {
		t.Fatalf("6 tracks were placed before the share dropped: %d file records, %d tracks linked (want 6 and 6)", rows, linked)
	}
}
