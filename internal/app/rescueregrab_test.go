package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestRescuedTorrentIsNotGrabbedFromAMirror is audit R2-3 (field notes item
// 126): a stalled torrent rescued from one indexer was grabbed again, the
// same torrent, from another indexer listing the same release (the
// blocklist only held it for the indexer it came from), and stalled again.
// A rescue now blocklists the release on every indexer.
func TestRescuedTorrentIsNotGrabbedFromAMirror(t *testing.T) {
	t.Parallel()
	release := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{{Title: release, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001}}, nil)
	mirror := testfakes.NewIndexer(true, "ixkey-mirror", []testfakes.Release{{Title: release, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 40, TMDbID: 812001}})
	t.Cleanup(mirror.Close)
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": "Mirror", "kind": "torznab", "url": mirror.URL, "apiKey": "ixkey-mirror",
		"priority": 25, "enabled": true, "enableRss": true, "enableSearch": true, "categories": []int{2000}}, nil), http.StatusCreated)
	w.qbit.Stick(release, testfakes.Stuck{State: "stalledDL", Seeds: 0, Speed: 0})
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, nil), http.StatusCreated)
	ctx := context.Background()
	q := w.h.app.DB.Q
	// Wait for a poll to have read the stalled torrent from the client: a
	// download is created "queued" and the next poll (every 40 ms) makes it
	// "downloading", and Rescue only acts on the status it was given, so a
	// row read as "queued" just before that poll was left alone.
	var first dbgen.Download
	waitFor(t, "the first grab, polled", 20*time.Second, func() bool {
		rows, _ := q.ListActiveDownloads(ctx)
		if len(rows) == 1 && rows[0].Status == "downloading" && rows[0].ClientState != "" {
			first = rows[0]
			return true
		}
		return false
	})
	// The swarm dies where it was grabbed; the mirror still shows cached
	// seeders, so its copy now wins the search.
	w.torznab.Releases[0].Seeders = 0
	ok, err := w.h.app.Downloads.Rescue(ctx, first, "Stalled: no seeders")
	if err != nil || !ok {
		t.Fatalf("rescue = %v %v", ok, err)
	}
	job := lastJob(t, w, "film_search")
	if rows, _ := q.ListActiveDownloads(ctx); len(rows) != 0 {
		t.Fatalf("the rescued torrent was grabbed again from %s: %q (%s)", rows[0].Indexer, rows[0].Title, job["message"])
	}
}
