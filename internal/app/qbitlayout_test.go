package app_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestNoSubfolderLayoutIsNotImported is audit C1-2 (field notes item 135):
// with qBittorrent's Torrent content layout "Don't create subfolder", a
// torrent of several files lands loose in the save folder and qBittorrent
// reports the save folder itself as its content path. The importer used to
// walk that whole folder and import the biggest video in it, another
// download's film, under this film's name. Now, as in Sonarr and Radarr,
// it isn't imported: the queue says why and what to change, and nothing in
// the folder is touched.
func TestNoSubfolderLayoutIsNotImported(t *testing.T) {
	rel := northlightReleases[0]
	rel.Files = []testfakes.TorrentFile{
		{Path: rel.Title + ".mkv", Size: 2 << 20},
		{Path: "Sample/" + rel.Title + ".sample.mkv", Size: 1 << 10},
		{Path: rel.Title + ".nfo", Size: 1 << 10},
	}
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	t.Parallel()
	w.qbit.Configure(func(q *testfakes.QBit) { q.NoSubfolder = true })
	other := filepath.Join(w.downloads, "Other.Film.2023.2160p.UHD.BluRay.REMUX.HDR.HEVC-GRP.mkv")
	if err := os.WriteFile(other, make([]byte, 6<<20), 0o644); err != nil {
		t.Fatal(err)
	}

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var status, msg string
	waitFor(t, "the queue to say why it won't import", 15*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow("SELECT status, error FROM downloads").Scan(&status, &msg)
		return strings.Contains(msg, "Don't create subfolder")
	})
	if !strings.Contains(msg, "Create subfolder") {
		t.Errorf("the message doesn't say what to change: %q", msg)
	}
	// Give the poller time to have imported it if it was going to.
	looked := w.qbit.InfoCalls()
	waitFor(t, "the poller to look again", 15*time.Second, func() bool { return w.qbit.InfoCalls() >= looked+3 })
	w.c.do("GET", "/api/v1/films/"+id, nil, &film)
	if film["state"] == "ondisk" || status == "completed" || status == "imported" {
		t.Fatalf("imported from the shared save folder: state %v, download %s", film["state"], status)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("another download's file in the save folder was touched: %v", err)
	}
}

// TestNoSubfolderLayoutOneFileImports: a torrent of one file has its own
// path as its content path even with "Don't create subfolder", so it
// imports as usual.
func TestNoSubfolderLayoutOneFileImports(t *testing.T) {
	w := newFilmWorld(t, northlightReleases[:1], nil)
	t.Parallel()
	w.qbit.Configure(func(q *testfakes.QBit) { q.NoSubfolder = true })
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
}
