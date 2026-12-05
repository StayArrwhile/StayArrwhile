package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestStalledDownloadIsRescued is F8 end to end, with the fakes: the best
// release has no seeders in qBittorrent. Once the rule's time is up (after
// the grace for new downloads), it is removed from qBittorrent with its
// data, blocklisted, searched again and the next release is grabbed (the
// removed one's hash freed by item 69). Activity's autopilot log, the
// queue's watch line and History all say why. A private torrent from the
// same search is left alone.
func TestStalledDownloadIsRescued(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-NOSEED", Size: 18 << 30, Age: 48 * time.Hour, Seeders: 80, TMDbID: 812001},
		{Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 17 << 30, Age: 40 * time.Hour, Seeders: 60, TMDbID: 812001},
	}
	fake := clock.NewFake(time.Now().UTC().Truncate(time.Second))
	w := newFilmWorld(t, rels, func(o *app.Options) { o.Clock = fake })
	// The indexer said 80 seeders; in the swarm there are none.
	w.qbit.Stick(rels[0].Title, testfakes.Stuck{State: "stalledDL", Seeds: 0})

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["UHD-2160p"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))

	type queue struct {
		Items []struct {
			ID     int64
			Title  string
			Status string
			Watch  string
		}
	}
	var q queue
	waitFor(t, "the first grab", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Title == rels[0].Title
	})
	// Past the grace (15 min): the no-seeders clock starts.
	fake.Advance(16 * time.Minute)
	waitFor(t, "the watch line", 10*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && strings.HasPrefix(q.Items[0].Watch, "No seeders for")
	})
	// 61 minutes without seeders: rescued, and the next release grabbed.
	fake.Advance(61 * time.Minute)
	waitFor(t, "the rescue and the next grab", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Title == rels[1].Title
	})
	if len(w.qbit.RemovedWithData) != 1 {
		t.Fatalf("removed with data = %v, want the stalled torrent", w.qbit.RemovedWithData)
	}
	var bl []map[string]any
	expect(t, w.c.do("GET", "/api/v1/blocklist", nil, &bl), http.StatusOK)
	if len(bl) != 1 || bl[0]["sourceTitle"] != rels[0].Title || !strings.Contains(bl[0]["reason"].(string), "No seeders for 1 h") {
		t.Fatalf("blocklist = %v", bl)
	}
	var log struct {
		Entries []struct{ Area, Action, Title, Reason, Detail string }
	}
	expect(t, w.c.do("GET", "/api/v1/autopilot/log", nil, &log), http.StatusOK)
	if len(log.Entries) != 1 || log.Entries[0].Action != "rescued" || log.Entries[0].Title != "Northlight (2024)" ||
		!strings.Contains(log.Entries[0].Reason, "your rule: 1 h") || !strings.HasPrefix(log.Entries[0].Detail, rels[0].Title) {
		t.Fatalf("autopilot log = %+v", log.Entries)
	}
	var hist []map[string]any
	waitFor(t, "history", 5*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id+"/history", nil, &hist)
		for _, h := range hist {
			if h["event"] == "failed" && h["data"].(map[string]any)["rescue"] == true {
				return true
			}
		}
		return false
	})
}

// TestPrivateTorrentIsLeftAlone: "never for private trackers" (on by
// default) reads the .torrent's private flag at grab time.
func TestPrivateTorrentIsLeftAlone(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-PRIV", Size: 18 << 30, Age: 48 * time.Hour, Seeders: 80, TMDbID: 812001, Private: true},
	}
	fake := clock.NewFake(time.Now().UTC().Truncate(time.Second))
	w := newFilmWorld(t, rels, func(o *app.Options) { o.Clock = fake })
	w.qbit.Stick(rels[0].Title, testfakes.Stuck{State: "stalledDL", Seeds: 0})
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["UHD-2160p"], "monitored": true, "search": true}, nil), http.StatusCreated)
	var q struct {
		Items []struct {
			Title   string
			Private bool
			Watch   string
		}
	}
	waitFor(t, "the grab", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1
	})
	if !q.Items[0].Private {
		t.Fatalf("queue item = %+v, want it marked private", q.Items[0])
	}
	fake.Advance(5 * time.Hour)
	// A few polls at the new time (each asks qBittorrent for its list).
	calls := w.qbit.InfoCalls()
	waitFor(t, "three polls", 10*time.Second, func() bool { return w.qbit.InfoCalls() >= calls+3 })
	w.c.do("GET", "/api/v1/queue", nil, &q)
	if len(q.Items) != 1 || q.Items[0].Watch != "" || len(w.qbit.RemovedWithData) != 0 {
		t.Fatalf("a private torrent was judged: %+v, removed %v", q.Items, w.qbit.RemovedWithData)
	}
}
