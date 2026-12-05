package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestSearchDecidesOnTheFileAsItIsNow is audit R2-4 (field notes item 126):
// a film search read the film's file, then waited on a slow indexer; a
// download that finished and imported meanwhile left the queue, so the
// search judged releases against the file as it was before and grabbed
// the film again. The search now reads the film again once it has its turn.
func TestSearchDecidesOnTheFileAsItIsNow(t *testing.T) {
	release := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{{Title: release, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001}}, nil)
	t.Parallel()
	w.qbit.Stick(release, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1000})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := film["id"].(float64)
	ctx := context.Background()
	q := w.h.app.DB.Q
	var first dbgen.Download
	waitFor(t, "the first grab", 20*time.Second, func() bool {
		rows, _ := q.ListActiveDownloads(ctx)
		if len(rows) == 1 && rows[0].Status == "downloading" {
			first = rows[0]
			return true
		}
		return false
	})
	// A slow indexer: the search reads the film, then waits on it.
	w.torznab.Set(0, 3*time.Second)
	before := w.torznab.QueryCount()
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+jsonNum(id)+"/search", nil, &job), http.StatusAccepted)
	waitFor(t, "the search to reach the indexer", 10*time.Second, func() bool { return w.torznab.QueryCount() > before })
	w.torznab.Set(0, 0)
	// Meanwhile the first download finishes and imports.
	w.qbit.Unstick(release)
	waitFor(t, "the first download's import", 10*time.Second, func() bool {
		d, _ := q.GetDownload(ctx, first.ID)
		return d.Status == "imported"
	})
	jid := jsonNum(job["id"].(float64))
	waitFor(t, "the search job", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/jobs/"+jid, nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	var n int
	_ = w.h.app.DB.SQL.QueryRow("SELECT COUNT(*) FROM downloads WHERE item_kind = 'film'").Scan(&n)
	if n > 1 {
		t.Fatalf("the film was grabbed again after its download imported (%d downloads; the search said %v)", n, job["message"])
	}
}
