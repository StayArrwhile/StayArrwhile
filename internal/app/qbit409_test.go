package app_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// lastJob waits for the newest job of kind to finish and returns it.
func lastJob(t *testing.T, w *filmWorld, kind string) map[string]any {
	t.Helper()
	var last map[string]any
	waitFor(t, "a finished "+kind, 30*time.Second, func() bool {
		var list []map[string]any
		w.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &list)
		for _, j := range list { // newest first
			if j["kind"] == kind {
				last = j
				return j["status"] == "done" || j["status"] == "failed"
			}
		}
		return false
	})
	return last
}

// TestQBittorrent409InAnotherCategory is field notes item 59: a film search
// failed five times on "qBittorrent answered 409 Conflict", because the
// torrent was already in qBittorrent (added by the old Radarr). Now the
// search fails once, says where it is and what to do, and is not retried;
// a grab by hand says the same with a 409, and the client isn't marked as
// failing.
func TestQBittorrent409InAnotherCategory(t *testing.T) {
	rels := northlightReleases[:1]
	w := newFilmWorld(t, rels, nil)
	t.Parallel()
	data, _ := testfakes.MakeTorrent(rels[0].Title, testfakes.FilesFor(rels[0]))
	w.qbit.AddedElsewhere(data, "radarr")

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	job := lastJob(t, w, "film_search")
	msg, _ := job["message"].(string)
	if job["status"] != "failed" || job["attempts"] != float64(1) {
		t.Fatalf("the search should fail once, for good: %v", job)
	}
	for _, want := range []string{rels[0].Title + ` is already in qBittorrent, in the category "radarr"`, `follows only its own category, "stayarr-films"`, `Move it to "stayarr-films"`} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
	if strings.Contains(msg, "409") {
		t.Errorf("message %q shows the code, not words", msg)
	}
	// Nothing queued to try it again.
	var n int
	if err := w.h.app.DB.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM jobs WHERE kind = 'film_search' AND status IN ('queued', 'running')`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d film searches waiting (err %v)", n, err)
	}
	if got := w.qbit.Added(); len(got) != 0 {
		t.Fatalf("added %v", got)
	}

	// By hand: a 409 with the same words.
	id := jsonNum(film["id"].(float64))
	var res map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	var prob map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, &prob), http.StatusConflict)
	if prob["title"] != "Already in qBittorrent" || !strings.Contains(prob["detail"].(string), `in the category "radarr"`) {
		t.Fatalf("problem = %v", prob)
	}
	// The client is fine: Health doesn't say otherwise.
	var checks []map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	for _, c := range checks {
		if strings.HasPrefix(c["id"].(string), "client-") {
			t.Fatalf("the client was marked as failing: %v", c)
		}
	}
}

// TestQBittorrent409InOurCategoryAttaches: the torrent is already in
// qBittorrent in StayArrwhile's own category (added again after a restore,
// or by hand): the grab takes it on, it shows in Activity and imports.
func TestQBittorrent409InOurCategoryAttaches(t *testing.T) {
	rels := northlightReleases[:1]
	w := newFilmWorld(t, rels, nil)
	t.Parallel()
	data, _ := testfakes.MakeTorrent(rels[0].Title, testfakes.FilesFor(rels[0]))
	w.qbit.AddedElsewhere(data, "stayarr-films")

	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, nil), http.StatusCreated)
	if job := lastJob(t, w, "film_search"); job["status"] != "done" {
		t.Fatalf("search: %v", job)
	}
	// The download it took on, whatever it's at: the torrent is complete,
	// so under load its import can be done, and gone from the queue, before
	// the queue is read (it failed that way in a busy pre-flight, v0.4.3).
	var n int
	if err := w.h.app.DB.SQL.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM downloads WHERE title = ? AND status != 'failed'`, rels[0].Title).Scan(&n); err != nil || n != 1 {
		t.Fatalf("%d downloads taken on for %s (err %v)", n, rels[0].Title, err)
	}
	file := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	waitFor(t, "the import", 20*time.Second, func() bool { _, err := os.Stat(file); return err == nil })
}
