package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 137, W1-2: Remove client deleted every download it was
// following (they cascade), so the torrent kept running untracked and the
// next search grabbed the title again. It's refused, in plain words, while
// the client has downloads on their way or waiting to import.
func TestRemovingAClientWithDownloadsOnTheirWayIsRefused(t *testing.T) {
	rels := northlightReleases[:2]
	w := newFilmWorld(t, rels, nil)
	for _, r := range rels {
		w.qbit.Stick(r.Title, testfakes.Stuck{State: "downloading", Seeds: 9, Speed: 4 << 20})
	}
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	grab(t, w, jsonNum(film["id"].(float64)), 0)
	var q queueView
	waitFor(t, "the download in the queue", 10*time.Second, func() bool { w.c.do("GET", "/api/v1/queue", nil, &q); return len(q.Items) == 1 })
	var clients []map[string]any
	expect(t, w.c.do("GET", "/api/v1/clients", nil, &clients), http.StatusOK)
	var qbit string
	for _, c := range clients {
		if c["kind"] == "qbittorrent" {
			qbit = jsonNum(c["id"].(float64))
		}
	}
	expect(t, w.c.do("DELETE", "/api/v1/clients/"+qbit, nil, nil), http.StatusConflict)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "1 download") || !strings.Contains(body, "switch it off") {
		t.Errorf("the refusal should say why and what to do: %s", body)
	}
	w.c.do("GET", "/api/v1/queue", nil, &q)
	if len(q.Items) != 1 {
		t.Fatalf("the download was forgotten: %d in the queue", len(q.Items))
	}
	// Once it's gone from the queue, the client can go.
	expect(t, w.c.do("DELETE", "/api/v1/queue/"+jsonNum(float64(q.Items[0].ID)), nil, nil), http.StatusNoContent)
	expect(t, w.c.do("DELETE", "/api/v1/clients/"+qbit, nil, nil), http.StatusNoContent)
}
