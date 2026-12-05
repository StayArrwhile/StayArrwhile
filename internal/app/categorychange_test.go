package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestCategoryChangeKeepsDownloadsInFlight is audit R2-5 (field notes item
// 126): changing a download client's film category made the poll look
// only in the new category, so every download in flight read as gone: it
// was failed ("disappeared") and searched again while the torrent kept
// downloading, untracked, in the old category. A download is now looked up
// by its hash in any category before it counts as gone.
func TestCategoryChangeKeepsDownloadsInFlight(t *testing.T) {
	release := northlightReleases[0].Title
	w := newSeriesWorld(t, northlightReleases[:1])
	t.Parallel()
	w.qbit.Stick(release, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1 << 20})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	waitFor(t, "the grab", 15*time.Second, func() bool { return len(w.qbit.Added()) == 1 })

	// The owner renames the film category.
	var clients []map[string]any
	expect(t, w.c.do("GET", "/api/v1/clients", nil, &clients), http.StatusOK)
	c := clients[0]
	in := map[string]any{}
	for _, k := range []string{"kind", "name", "host", "port", "useSsl", "urlBase", "username", "tvCategory", "musicCategory", "priority", "enabled", "removeCompleted"} {
		in[k] = c[k]
	}
	in["category"] = "movies"
	expect(t, w.c.do("PUT", "/api/v1/clients/"+jsonNum(c["id"].(float64)), in, nil), http.StatusOK)

	// Past the grace a download gets before "gone" counts.
	w.clock.Advance(3 * time.Minute)
	if _, err := w.h.app.Downloads.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status, errText string
	_ = w.h.app.DB.SQL.QueryRow("SELECT status, error FROM downloads").Scan(&status, &errText)
	if status == "failed" {
		t.Fatalf("a category change failed the download in flight: %s", errText)
	}
	// It finishes in the old category, and is imported from there.
	w.qbit.Unstick(release)
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+jsonNum(film["id"].(float64)), nil, &film)
		return film["state"] == "ondisk"
	})
}
