package app_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// A title's search is a Rerun job (item 168's
// TestSearchDecidesOnTheFileAsItIsNow): asked for while it runs, it runs
// again. Searches reach indexers, so the rerun must respect them: every ask
// made during one run comes to one more search, never one each; the rerun
// goes through the indexer's limits and rests like any search; and nothing
// automatic makes a title search in a loop. Counted at a fake indexer.

// searchWorld is a film no release fits, so a search asks the indexer and
// grabs nothing: every search counts the same queries.
func searchWorld(t *testing.T) (*filmWorld, string) {
	t.Helper()
	w := newFilmWorld(t, []testfakes.Release{{Title: "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", Size: 11 << 30, Age: 50 * time.Hour, Seeders: 90, TMDbID: 812002}}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	return w, jsonNum(film["id"].(float64))
}

// search asks for the film's search and says which job answered.
func search(t *testing.T, w *filmWorld, id string) (jobID float64) {
	t.Helper()
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/search", nil, &job), http.StatusAccepted)
	return job["id"].(float64)
}

func waitSearchDone(t *testing.T, w *filmWorld, id float64) map[string]any {
	t.Helper()
	var job map[string]any
	waitFor(t, "the search job", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/jobs/"+jsonNum(id), nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	return job
}

func TestAsksDuringASearchCollapseIntoOneMore(t *testing.T) {
	t.Parallel()
	w, id := searchWorld(t)
	// One search alone: how many queries it makes.
	before := w.torznab.QueryCount()
	waitSearchDone(t, w, search(t, w, id))
	per := w.torznab.QueryCount() - before
	if per == 0 {
		t.Fatal("a search asked the indexer nothing")
	}

	// A slow indexer holds the next search while it is asked ten times more.
	w.torznab.Set(0, 2*time.Second)
	before = w.torznab.QueryCount()
	first := search(t, w, id)
	waitFor(t, "the search to reach the indexer", 10*time.Second, func() bool { return w.torznab.QueryCount() > before })
	for range 10 {
		if j := search(t, w, id); j != first {
			t.Fatalf("an ask while it ran got job %v, not the running %v", j, first)
		}
	}
	w.torznab.Set(0, 0)
	waitSearchDone(t, w, first)
	if got := w.torznab.QueryCount() - before; got != 2*per {
		t.Fatalf("ten asks during one search made %d queries; want %d (the search, then one more)", got, 2*per)
	}
}

func TestASearchsRerunKeepsTheIndexersRest(t *testing.T) {
	t.Parallel()
	// A lone search whose indexer says 429 for an hour: what it asks.
	lone, loneID := searchWorld(t)
	lone.torznab.RateLimit(time.Hour)
	waitSearchDone(t, lone, search(t, lone, loneID))
	want := lone.torznab.QueryCount()

	// The same, held by a slow indexer while it is asked five times more:
	// the rerun runs after the 429, and asks the resting indexer nothing.
	w, id := searchWorld(t)
	w.torznab.Set(0, 2*time.Second)
	w.torznab.RateLimit(time.Hour)
	before := w.torznab.QueryCount()
	first := search(t, w, id)
	waitFor(t, "the search to reach the indexer", 10*time.Second, func() bool { return w.torznab.QueryCount() > before })
	for range 5 {
		if j := search(t, w, id); j != first {
			t.Fatalf("an ask while it ran got job %v, not the running %v", j, first)
		}
	}
	waitSearchDone(t, w, first)
	if got := w.torznab.QueryCount(); got != want {
		t.Fatalf("a search and its rerun asked an indexer resting after a 429 %d times; a lone search asks %d", got, want)
	}
}

// An indexer's rest queues the search for later (withGaps' retry, args of
// its own, a few tries at most), never a rerun now: a search with nothing
// asked during it runs once, and the indexer hears from it once.
func TestARestingIndexerNeverMakesASearchLoop(t *testing.T) {
	t.Parallel()
	w, id := searchWorld(t)
	w.torznab.RateLimit(time.Hour)
	before := w.torznab.QueryCount()
	waitSearchDone(t, w, search(t, w, id))
	asked := w.torznab.QueryCount() - before
	var runs, later int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT COUNT(*) FROM jobs WHERE kind = 'film_search' AND started_at > 0`).Scan(&runs)
	_ = w.h.app.DB.SQL.QueryRow(`SELECT COUNT(*) FROM jobs WHERE kind = 'film_search' AND status = 'queued' AND run_after > ?`,
		time.Now().Add(30*time.Second).UnixMilli()).Scan(&later)
	if runs != 1 || later > 1 {
		t.Fatalf("one search, its indexer resting: %d runs, %d queued for later; want 1 run and at most one retry later", runs, later)
	}
	if got := w.torznab.QueryCount() - before; got != asked {
		t.Fatalf("the indexer heard %d queries after the search ended, want none", got-asked)
	}
}
