package app_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestBlockedDownloadGoneFromTheClient is item 113: Pluribus S01E09's
// files were removed by qBittorrent's share limit before its import, and
// the card said "Download folder not found", suggested a remote path
// mapping, offered only Try again and Inspect, and held every release of
// the episode: a person's own search showed each one "Already
// downloading". The card now says the download is gone, offers Remove and
// search again and Remove, and a person's search isn't held by it.
func TestBlockedDownloadGoneFromTheClient(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases[:2], nil)
	release := northlightReleases[0].Title
	hidden := filepath.Join(t.TempDir(), "complete")
	w.qbit.Configure(func(q *testfakes.QBit) {
		q.SaveDir = hidden
		q.ReportPath = reportAs(hidden, "/srv/qbittorrent/complete")
	})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)

	var q queueView
	waitFor(t, "the import to block on the path it can't see", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "blocked"
	})
	// Every card offers a way out: Remove download.
	if b := q.Items[0].Blocked; b == nil || b.Code != "path_missing" || !offers(b.Choices, "retry", "inspect", "remove") {
		t.Fatalf("the card while the client has it = %+v", b)
	}
	dl := jsonNum(float64(q.Items[0].ID))

	// qBittorrent's share limit removes it, files and all.
	w.qbit.Drop(release)
	expect(t, w.c.do("POST", "/api/v1/queue/"+dl+"/resolve", map[string]string{"action": "retry"}, nil), http.StatusAccepted)
	waitFor(t, "the card to say the download is gone", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Blocked != nil && q.Items[0].Blocked.Title == "Download gone from the client"
	})
	b := q.Items[0].Blocked
	if !offers(b.Choices, "blocklist_search", "remove") || offers(b.Choices, "retry") || strings.Contains(b.Detail, "remote path mapping") {
		t.Fatalf("the card once the client lost it = %+v", b)
	}

	// A person's own search isn't held by it: no release says "Already
	// downloading".
	var res struct {
		Decisions []struct {
			Candidate  struct{ Title string }
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions) != 2 {
		t.Fatalf("decisions = %+v", res.Decisions)
	}
	for _, d := range res.Decisions {
		for _, r := range d.Rejections {
			if r.Code == "already_in_queue" {
				t.Fatalf("%s is held by the download stuck in Needs you: %s", d.Candidate.Title, r.Message)
			}
		}
	}

	// Remove and search again blocklists it and clears the card.
	expect(t, w.c.do("POST", "/api/v1/queue/"+dl+"/resolve", map[string]string{"action": "blocklist_search"}, nil), http.StatusAccepted)
	var bl []struct{ SourceTitle string }
	expect(t, w.c.do("GET", "/api/v1/blocklist", nil, &bl), http.StatusOK)
	if len(bl) != 1 || bl[0].SourceTitle != release {
		t.Fatalf("blocklist = %+v", bl)
	}
}

func offers(choices []struct{ Action, Label string }, actions ...string) bool {
	for _, a := range actions {
		found := false
		for _, c := range choices {
			found = found || c.Action == a
		}
		if !found {
			return false
		}
	}
	return true
}
