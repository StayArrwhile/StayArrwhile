package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestARemovedReleaseCanBeGrabbedAgain is field notes item 69: "Block and
// search again" removes a download, and its row stays (one row per client
// and torrent hash, UNIQUE). Grabbing the same torrent again by hand, with
// Override, used to hit that index and answer "That release is already in
// the queue". A removed (or failed) download's hash is freed for a new
// grab, History says "grabbed again", and a release that really is in the
// queue still gets "already in the queue".
func TestARemovedReleaseCanBeGrabbedAgain(t *testing.T) {
	rels := []testfakes.Release{{
		Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 18 << 30, Age: 48 * time.Hour, Seeders: 60, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: "Sample/northlight.sample.mkv", Size: 512 << 10}, {Path: "readme.nfo", Size: 100}},
	}}
	w := newFilmWorld(t, rels, nil)
	t.Parallel()
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["UHD-2160p"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))

	type queue struct {
		Items []struct {
			ID     int64
			Status string
		}
	}
	var q queue
	waitFor(t, "a blocked import", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "blocked"
	})
	first := q.Items[0].ID
	expect(t, w.c.do("POST", "/api/v1/queue/"+jsonNum(float64(first))+"/resolve", map[string]string{"action": "blocklist_search"}, nil), http.StatusAccepted)
	waitFor(t, "the queue to empty", 10*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 0
	})

	// The person searches by hand and grabs the same (blocklisted) release.
	var res map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	var item map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, &item), http.StatusCreated)
	if item["title"] != rels[0].Title || int64(item["id"].(float64)) == first {
		t.Fatalf("grabbed again = %v, want a new download for %s", item, rels[0].Title)
	}
	if got := w.qbit.Added(); len(got) != 2 {
		t.Fatalf("client adds = %v, want the release sent twice", got)
	}

	// While it is in the queue, a second grab is still "already in the queue".
	var p struct{ Title, Detail string }
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, &p), http.StatusConflict)
	if p.Title != "Already downloading" && !strings.Contains(p.Title, "Already in") {
		t.Fatalf("second grab = %+v", p)
	}

	// History says it was grabbed again; the first attempt keeps its rows.
	var hist []map[string]any
	waitFor(t, "history", 5*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id+"/history", nil, &hist)
		n := 0
		for _, h := range hist {
			if h["event"] == "grabbed" {
				n++
			}
		}
		return n == 2
	})
	var again, firstGrab map[string]any
	for _, h := range hist {
		if h["event"] != "grabbed" {
			continue
		}
		if again == nil {
			again = h // newest first
		} else {
			firstGrab = h
		}
	}
	if d := again["data"].(map[string]any); d["again"] != true {
		t.Fatalf("the second grab's history = %v, want again: true", again)
	}
	if d := firstGrab["data"].(map[string]any); d["again"] == true || int64(firstGrab["downloadId"].(float64)) != first {
		t.Fatalf("the first grab's history = %v, want it kept on download %d", firstGrab, first)
	}
}
