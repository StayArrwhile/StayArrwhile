package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestLongRestIsTriedEvery30Minutes is field notes item 60: The Pirate Bay
// rested from 10:29 to 17:57 after a run of failures, though sites like it
// are often back within minutes. Now a plain error's rest is capped at 3
// hours, a rest longer than 30 minutes gets one light test every 30
// minutes, and the first success ends it. A rate limit keeps its own rest
// and isn't tested during it.
func TestLongRestIsTriedEvery30Minutes(t *testing.T) {
	fake := clock.NewFake(time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC))
	h := bootWith(t, t.TempDir(), func(o *app.Options) { o.Clock = fake })
	c := h.client()
	createOwner(t, c)
	w := &indexerWorld{h: h, c: c}
	bay := testfakes.NewIndexer(true, "bay-key", northlightReleases)
	t.Cleanup(bay.Close)
	bay.Now = fake.Now
	id := w.addTorznab(t, "Bay", bay.URL, "bay-key", nil)
	ctx := context.Background()
	ixs := h.app.Indexers

	// Seven failures in a row, each after the last rest ended: rests of 5,
	// 15, 45, 135 minutes, then 405, which is capped at 3 hours.
	bay.Set(http.StatusBadGateway, 0)
	var st map[string]any
	for i := 0; i < 7; i++ {
		w.searchFilm(t)
		st = status(w.indexer(t, id))
		if until := int64(st["disabledUntil"].(float64)); until > fake.Now().UnixMilli() && i < 6 {
			fake.Set(time.UnixMilli(until).Add(time.Second))
		}
	}
	if st["state"] != "backoff" || st["reason"] != "error" {
		t.Fatalf("after 7 failures: %v", st)
	}
	restEnds := time.UnixMilli(int64(st["disabledUntil"].(float64)))
	if rest := restEnds.Sub(fake.Now()); rest != 3*time.Hour {
		t.Fatalf("a plain error rests %s, want the 3-hour cap", rest)
	}

	// Health says so.
	var checks []map[string]any
	expect(t, c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	said := false
	for _, hc := range checks {
		if hc["id"] == "indexer-"+jsonNum(float64(id)) {
			said = strings.Contains(hc["detail"].(string), "It's tested every 30 minutes meanwhile, and comes back at the first success.") &&
				hc["retryIndexerId"] == float64(id)
		}
	}
	if !said {
		t.Fatalf("health doesn't say a long rest is tested: %v", checks)
	}

	// 10 minutes in: too soon for a test.
	calls := bay.QueryCount()
	fake.Advance(10 * time.Minute)
	if tested, _, err := ixs.HealthCheck(ctx); err != nil || tested != 0 || bay.QueryCount() != calls {
		t.Fatalf("10 min into the rest: tested %d (err %v), %d calls", tested, err, bay.QueryCount()-calls)
	}
	// 30 minutes in: one light test. The site is still down, so the rest stays as it was.
	fake.Advance(20 * time.Minute)
	if tested, recovered, _ := ixs.HealthCheck(ctx); tested != 1 || recovered != 0 || bay.QueryCount() != calls+1 {
		t.Fatalf("30 min into the rest: tested %d, recovered %d, %d calls", tested, recovered, bay.QueryCount()-calls)
	}
	st = status(w.indexer(t, id))
	if st["state"] != "backoff" || !time.UnixMilli(int64(st["disabledUntil"].(float64))).Equal(restEnds) {
		t.Fatalf("a failed light test changed the rest: %v", st)
	}
	// 15 minutes later: not yet (the last test was 15 minutes ago).
	fake.Advance(15 * time.Minute)
	if tested, _, _ := ixs.HealthCheck(ctx); tested != 0 {
		t.Fatalf("tested again %d after 15 min", tested)
	}
	// The site comes back; the next test, 30 minutes after the last, ends the rest.
	bay.Set(0, 0)
	fake.Advance(15 * time.Minute)
	if tested, recovered, _ := ixs.HealthCheck(ctx); tested != 1 || recovered != 1 {
		t.Fatalf("an hour into the rest: tested %d, recovered %d", tested, recovered)
	}
	st = status(w.indexer(t, id))
	if st["state"] != "healthy" || st["disabledUntil"] != float64(0) || st["failures"] != float64(0) {
		t.Fatalf("after a good light test: %v", st)
	}
	if res := w.searchFilm(t); len(res) != 1 || res[0].Skipped != "" || res[0].Count == 0 {
		t.Fatalf("searched again: %+v", res)
	}

	// A rate limit keeps its own rest and is left alone during it.
	bay.Set(0, 0)
	bay.RateLimit(5 * time.Hour)
	w.searchFilm(t)
	st = status(w.indexer(t, id))
	if st["reason"] != "rate_limited" || time.UnixMilli(int64(st["disabledUntil"].(float64))).Sub(fake.Now()) != 5*time.Hour {
		t.Fatalf("a 429 asking for 5 hours: %v", st)
	}
	calls = bay.QueryCount()
	for i := 0; i < 4; i++ {
		fake.Advance(30 * time.Minute)
		if tested, _, _ := ixs.HealthCheck(ctx); tested != 0 {
			t.Fatal("a rate-limited indexer was tested during its rest")
		}
	}
	if bay.QueryCount() != calls {
		t.Fatal("a rate-limited indexer was called during its rest")
	}
}

// TestRestingSaysTryNow: Health says when a resting indexer comes back and
// offers Try now, which lifts the rest and tests it (item 60).
func TestRestingSaysTryNow(t *testing.T) {
	t.Parallel()
	w := newIndexerWorld(t)
	bay := testfakes.NewIndexer(true, "bay-key", northlightReleases)
	t.Cleanup(bay.Close)
	id := w.addTorznab(t, "Bay", bay.URL, "bay-key", nil)
	bay.FailNextWith(3, http.StatusBadGateway)
	for i := 0; i < 3; i++ {
		w.searchFilm(t)
	}
	var checks []map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	var hc map[string]any
	for _, c := range checks {
		if strings.HasPrefix(c["id"].(string), "indexer-") {
			hc = c
		}
	}
	if hc == nil {
		t.Fatalf("no indexer check in %v", checks)
	}
	until := clockAt(status(w.indexer(t, id))["disabledUntil"].(float64))
	if hc["state"] != "▲ Resting until "+until || hc["retryIndexerId"] != float64(id) ||
		strings.Contains(hc["detail"].(string), "tested every 30 minutes") { // a 5-minute rest isn't tested meanwhile
		t.Fatalf("health check = %v", hc)
	}
	var res map[string]any
	expect(t, w.c.do("POST", "/api/v1/indexers/"+jsonNum(float64(id))+"/retry", nil, &res), http.StatusOK)
	if res["ok"] != true {
		t.Fatalf("try now = %v", res)
	}
	if st := status(w.indexer(t, id)); st["state"] != "healthy" {
		t.Fatalf("after Try now: %v", st)
	}
}
