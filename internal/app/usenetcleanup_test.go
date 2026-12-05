package app_test

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestUsenetRemoveAfterImportDeletesTheFolder is audit C1-4 (field notes
// item 135): "Remove after import" deleted a finished SABnzbd job "with its
// files", but SABnzbd's del_files removes only a job's incomplete folder:
// the finished folder (the NFO, the sample, anything not imported) stayed
// for good, while the note said "with its files". StayArrwhile now deletes
// the download's own folder itself.
func TestUsenetRemoveAfterImportDeletesTheFolder(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	t.Parallel()
	title := "Glass.Harbour.2025.1080p.BluRay.x264-FLUX"
	nzb := testfakes.NewIndexer(false, "ixkey-newznab", []testfakes.Release{{Title: title, Size: 11 << 30, Age: 5 * time.Hour, Grabs: 300}})
	t.Cleanup(nzb.Close)
	sab := testfakes.NewSAB("sab-api-key-1234", filepath.Join(w.downloads, "complete"))
	t.Cleanup(sab.Close)
	sab.Files[title] = []testfakes.TorrentFile{{Path: title + ".mkv", Size: 2 << 20}, {Path: title + ".nfo", Size: 1 << 10}, {Path: "Sample/" + title + ".sample.mkv", Size: 1 << 10}}
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": "Harbour", "kind": "newznab", "url": nzb.URL, "apiKey": "ixkey-newznab",
		"priority": 10, "enabled": true, "enableRss": true, "enableSearch": false}, nil), http.StatusCreated)
	u, _ := url.Parse(sab.URL)
	port, _ := strconv.Atoi(u.Port())
	expect(t, w.c.do("POST", "/api/v1/clients", map[string]any{"kind": "sabnzbd", "name": "SABnzbd", "host": u.Hostname(), "port": port,
		"secret": "sab-api-key-1234", "category": "stayarr-films", "enabled": true, "removeCompleted": true}, nil), http.StatusCreated)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": false}, &film), http.StatusCreated)
	expect(t, w.c.do("POST", "/api/v1/system/schedules/rss_sync/run", nil, nil), http.StatusAccepted)
	waitFor(t, "the clean-up after the import", 15*time.Second, func() bool {
		var cleanup string
		_ = w.h.app.DB.SQL.QueryRow("SELECT cleanup FROM downloads").Scan(&cleanup)
		return cleanup == "removed" || cleanup == "kept"
	})
	if _, err := os.Stat(filepath.Join(w.downloads, "complete", title)); !errors.Is(err, os.ErrNotExist) {
		var note string
		_ = w.h.app.DB.SQL.QueryRow("SELECT cleanup_note FROM downloads").Scan(&note)
		t.Fatalf("the finished download's folder is still there (%v); note %q", err, note)
	}
}
