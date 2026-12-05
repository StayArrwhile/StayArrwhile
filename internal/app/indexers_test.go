package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// indexerWorld is a booted app with an owner; indexers are added per test.
type indexerWorld struct {
	h *harness
	c *client
}

func newIndexerWorld(t *testing.T) *indexerWorld {
	t.Helper()
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	return &indexerWorld{h: h, c: c}
}

func (w *indexerWorld) addTorznab(t *testing.T, name, url, key string, extra map[string]any) int64 {
	t.Helper()
	in := map[string]any{"name": name, "kind": "torznab", "url": url, "apiKey": key, "priority": 25,
		"enabled": true, "enableRss": true, "enableSearch": true, "categories": []int{2000}}
	for k, v := range extra {
		in[k] = v
	}
	var ix map[string]any
	expect(t, w.c.do("POST", "/api/v1/indexers", in, &ix), http.StatusCreated)
	return int64(ix["id"].(float64))
}

func (w *indexerWorld) indexer(t *testing.T, id int64) map[string]any {
	t.Helper()
	var list []map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers", nil, &list), http.StatusOK)
	for _, ix := range list {
		if int64(ix["id"].(float64)) == id {
			return ix
		}
	}
	t.Fatalf("indexer %d not listed", id)
	return nil
}

func status(ix map[string]any) map[string]any { return ix["status"].(map[string]any) }

func (w *indexerWorld) searchFilm(t *testing.T) []indexers.Result {
	t.Helper()
	_, res, err := w.h.app.Indexers.SearchFilm(context.Background(), indexers.FilmQuery{Title: "Northlight", Year: 2024, TMDbID: 812001})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func clockAt(ms float64) string { return time.UnixMilli(int64(ms)).In(time.Local).Format("15:04") }

// Checklist 2: a 429 or a 5xx puts an indexer into back-off; the screen
// and the System health say "rate-limited until HH:MM"; the fix works.
func TestBackoffOn429And5xx(t *testing.T) {
	w := newIndexerWorld(t)
	bw := testfakes.NewIndexer(true, "bw-key", northlightReleases)
	t.Cleanup(bw.Close)
	id := w.addTorznab(t, "Breakwater", bw.URL, "bw-key", nil)

	bw.Set(http.StatusTooManyRequests, 0) // with Retry-After: 60
	start := time.Now()
	res := w.searchFilm(t)
	if len(res) != 1 || !strings.Contains(res[0].Error, "rate-limiting") {
		t.Fatalf("first search: %+v", res)
	}
	ix := w.indexer(t, id)
	st := status(ix)
	until := int64(st["disabledUntil"].(float64))
	if st["state"] != "backoff" || st["reason"] != "rate_limited" {
		t.Fatalf("status after 429: %v", st)
	}
	if d := time.UnixMilli(until).Sub(start); d < 55*time.Second || d > 70*time.Second {
		t.Errorf("rests for %s, want the Retry-After (60 s)", d)
	}
	// While it rests, searches skip it without asking.
	asked := bw.QueryCount()
	res = w.searchFilm(t)
	want := "Indexer Breakwater is resting until " + clockAt(float64(until)) + ": it asked to slow down"
	if len(res) != 1 || res[0].Skipped != want || bw.QueryCount() != asked {
		t.Fatalf("second search: %+v (want %q, asked %d → %d)", res, want, asked, bw.QueryCount())
	}
	// The System health item.
	var all []map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &all), http.StatusOK)
	var health []map[string]any // phase 9 adds other checks; find the indexer's
	for _, c := range all {
		if c["kind"] == "indexer" {
			health = append(health, c)
		}
	}
	if len(health) != 1 || health[0]["title"] != "Indexer Breakwater is resting: it asked to slow down" || health[0]["state"] != "▲ Resting until "+clockAt(float64(until)) ||
		health[0]["href"] != "/indexers" || health[0]["tone"] != "warn" {
		t.Errorf("health %v", all)
	}
	// The storm warning's fix: RSS reads it every 30 min instead of every sync.
	var advice []map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers/advice", nil, &advice), http.StatusOK)
	if len(advice) != 1 || advice[0]["suggestedMin"] != float64(30) || advice[0]["rssEveryMin"] != float64(15) || advice[0]["fixed"] != false {
		t.Fatalf("advice %v", advice)
	}
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/indexers/%d/rate-fix", id), map[string]any{"minutes": 30}, &ix), http.StatusOK)
	if ix["rssIntervalMin"] != float64(30) || ix["rssFixed"] != true || ix["rssIntervalBefore"] != float64(0) {
		t.Fatalf("after fix %v", ix)
	}
	expect(t, w.c.do("GET", "/api/v1/indexers/advice", nil, &advice), http.StatusOK)
	if len(advice) != 1 || advice[0]["fixed"] != true || advice[0]["rssPerDayAfter"] != float64(48) {
		t.Fatalf("advice after fix %v", advice)
	}
	// The indexer recovers; Retry lifts the back-off at once.
	bw.Set(0, 0)
	var tr map[string]any
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/indexers/%d/retry", id), nil, &tr), http.StatusOK)
	if tr["ok"] != true || status(w.indexer(t, id))["state"] != "healthy" {
		t.Fatalf("retry %v / %v", tr, status(w.indexer(t, id)))
	}
	// With the fix, RSS sync reads it once, then not again within 30 min.
	before := bw.QueryCount()
	for i := 0; i < 3; i++ {
		if _, err := w.h.app.Indexers.RSS(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := bw.QueryCount() - before; got != 1 {
		t.Errorf("RSS read it %d times in a row, want 1", got)
	}
	// Undo puts the interval back.
	expect(t, w.c.do("DELETE", fmt.Sprintf("/api/v1/indexers/%d/rate-fix", id), nil, &ix), http.StatusOK)
	if ix["rssIntervalMin"] != float64(0) || ix["rssFixed"] != false {
		t.Fatalf("after undo %v", ix)
	}

	// A 500 shows "failing" with the error; the third in a row rests it
	// for 5 minutes with "resting after errors" (v0.2.5: the first did).
	gull := testfakes.NewIndexer(true, "g-key", northlightReleases)
	t.Cleanup(gull.Close)
	gid := w.addTorznab(t, "Gull", gull.URL, "g-key", nil)
	gull.Set(http.StatusInternalServerError, 0)
	w.searchFilm(t)
	st = status(w.indexer(t, gid))
	if st["state"] != "failing" || st["reason"] != "error" || !strings.Contains(st["lastError"].(string), "server error") || st["disabledUntil"] != float64(0) {
		t.Fatalf("after one 500: %v", st)
	}
	start = time.Now()
	w.searchFilm(t)
	w.searchFilm(t)
	st = status(w.indexer(t, gid))
	if st["state"] != "backoff" || st["reason"] != "error" || !strings.Contains(st["lastError"].(string), "server error") {
		t.Fatalf("after three 500s: %v", st)
	}
	if d := time.UnixMilli(int64(st["disabledUntil"].(float64))).Sub(start); d < 4*time.Minute || d > 6*time.Minute {
		t.Errorf("a third 5xx in a row rests %s, want 5 min", d)
	}
	ix = w.indexer(t, gid)
	stats := ix["stats"].(map[string]any)
	if stats["failures24h"].(float64) < 1 || stats["success24h"].(float64) >= 100 || len(stats["bars"].([]any)) != 24 {
		t.Errorf("stats %v", stats)
	}
}

// Checklist 3: FlareSolverr-protected sites resolve through the proxy, and
// a timeout is reported clearly.
func TestFlareSolverrProtectedIndexer(t *testing.T) {
	w := newIndexerWorld(t)
	ix := testfakes.NewIndexer(true, "lh-key", northlightReleases)
	t.Cleanup(ix.Close)
	ch := &testfakes.Challenge{Next: ix.Handler(), Clearance: "cf-ok-1", UserAgent: "Mozilla/5.0 (FakeBrowser)"}
	site := httptest.NewServer(ch)
	t.Cleanup(site.Close)
	fs := testfakes.NewFlareSolverr()
	t.Cleanup(fs.Close)
	fs.Protect(site.URL, ch)

	// Without FlareSolverr the challenge is named, with the next step.
	var prob map[string]any
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": "Lighthouse", "kind": "torznab", "url": site.URL,
		"apiKey": "lh-key", "priority": 25, "enabled": true, "enableRss": true, "enableSearch": true}, &prob), http.StatusUnprocessableEntity)
	// Item 62: the step it stopped at, and the fix.
	if prob["step"] != "challenge" || !strings.Contains(fmt.Sprint(prob["fix"]), "Tick Route through FlareSolverr") {
		t.Errorf("no-FlareSolverr message: %v", prob)
	}
	expect(t, w.c.do("PUT", "/api/v1/indexers/options", map[string]any{"searchTimeoutS": 20,
		"flaresolverr": map[string]any{"url": fs.URL, "timeoutS": 10, "sessionMin": 30}}, nil), http.StatusOK)
	id := w.addTorznab(t, "Lighthouse", site.URL, "lh-key", map[string]any{"flaresolverr": true})
	res := w.searchFilm(t)
	if len(res) != 1 || res[0].Error != "" || res[0].Count != len(northlightReleases) {
		t.Fatalf("search through FlareSolverr: %+v", res)
	}
	var fsst map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers/flaresolverr", nil, &fsst), http.StatusOK)
	stats := fsst["stats"].(map[string]any)
	if fsst["configured"] != true || fmt.Sprint(fsst["usedBy"]) != "[Lighthouse]" || stats["solves"].(float64) < 1 || stats["version"] != "3.3.21" {
		t.Fatalf("FlareSolverr status %v", fsst)
	}
	solvesBefore := fs.CallCount()
	w.searchFilm(t) // the session is kept: no new solve
	if fs.CallCount() != solvesBefore {
		t.Errorf("solved again within the session: %d → %d", solvesBefore, fs.CallCount())
	}
	var ft map[string]any
	expect(t, w.c.do("POST", "/api/v1/indexers/flaresolverr/test", nil, &ft), http.StatusOK)
	if ft["ok"] != true || ft["solved"] != "Lighthouse" || !strings.HasPrefix(ft["message"].(string), "Solved Lighthouse's page in") {
		t.Fatalf("test challenge %v", ft)
	}

	// FlareSolverr times out: the search says so plainly, and the indexer
	// shows failing (it rests after three in a row; v0.2.5).
	fs.SetTimesOut(true)
	expect(t, w.c.do("PUT", "/api/v1/indexers/options", map[string]any{"searchTimeoutS": 20,
		"flaresolverr": map[string]any{"url": fs.URL, "timeoutS": 10, "sessionMin": 30}}, nil), http.StatusOK) // forgets sessions
	res = w.searchFilm(t)
	want := "Lighthouse FlareSolverr didn't solve the browser challenge within 10 s, so the request was skipped: check FlareSolverr is running, or give it longer under Settings · Indexers"
	if len(res) != 1 || res[0].Error != want {
		t.Fatalf("timeout: %+v\nwant %q", res, want)
	}
	st := status(w.indexer(t, id))
	if st["reason"] != "challenge" || st["state"] != "failing" {
		t.Errorf("status after timeout %v", st)
	}
	var health []map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &health), http.StatusOK)
	found := false
	for _, h := range health {
		found = found || (h["id"] == "flaresolverr" && h["state"] == "▲ Last solve failed")
	}
	if !found {
		t.Errorf("health has no FlareSolverr warning: %v", health)
	}
}

// Checklist 4: five indexers searched within the timeout; a slow one
// doesn't hold up the rest. Results are de-duplicated and capped.
func TestFiveIndexersOneSlow(t *testing.T) {
	w := newIndexerWorld(t)
	expect(t, w.c.do("PUT", "/api/v1/indexers/options", map[string]any{"searchTimeoutS": 2,
		"flaresolverr": map[string]any{"url": "", "timeoutS": 60, "sessionMin": 30}}, nil), http.StatusOK)
	names := []string{"Harbour", "Gull", "Lighthouse", "Breakwater", "Pier"}
	fakes := map[string]*testfakes.Indexer{}
	for i, n := range names {
		f := testfakes.NewIndexer(true, "k"+n, northlightReleases)
		t.Cleanup(f.Close)
		fakes[n] = f
		w.addTorznab(t, n, f.URL, "k"+n, map[string]any{"priority": 10 + i})
	}
	// Pier would answer after 30 s. The search must not wait for it: Pier
	// is cut off at its 2 s and the others' results come back. The whole
	// search isn't held to 2 s on the wall clock: each indexer's 2 s starts
	// once its request is sent, after its turn at the rate limiter, which
	// the world's own background work (an RSS sync of the same indexers)
	// can take first, so on a loaded machine the search ran to 6 s with
	// nothing wrong (CI, 5 Dec). What it never does is wait for Pier.
	const pierAnswersAfter = 30 * time.Second
	fakes["Pier"].Set(0, pierAnswersAfter)
	start := time.Now()
	cands, res, err := w.h.app.Indexers.SearchFilm(context.Background(), indexers.FilmQuery{Title: "Northlight", Year: 2024, TMDbID: 812001})
	took := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if took >= pierAnswersAfter/2 {
		t.Errorf("took %s: the slow indexer held the search up (it answers after %s; the timeout is 2 s)", took, pierAnswersAfter)
	}
	if len(res) != 5 {
		t.Fatalf("results %+v", res)
	}
	dups := 0
	for _, r := range res {
		switch r.Indexer {
		case "Pier":
			if r.Error != "Pier didn't answer within 2s, so its results were left out" {
				t.Errorf("slow indexer: %+v", r)
			}
			// Cut off at its timeout, not before: load can only make it later.
			if r.TookMs < 2000 {
				t.Errorf("Pier was given up on after %d ms, before its 2 s", r.TookMs)
			}
		default:
			if r.Error != "" || r.Count != len(northlightReleases) {
				t.Errorf("%s: %+v", r.Indexer, r)
			}
			dups += r.Duplicates
		}
	}
	// Four indexers list the same five releases: one copy each is kept,
	// from the preferred indexer (Harbour, priority 10).
	if len(cands) != len(northlightReleases) || dups != 3*len(northlightReleases) {
		t.Errorf("%d candidates, %d duplicates", len(cands), dups)
	}
	for _, c := range cands {
		if c.Indexer != "Harbour" {
			t.Errorf("kept %s's copy of %s, want Harbour's", c.Indexer, c.Title)
		}
	}
	// A per-indexer cap of 2 keeps two of Harbour's results.
	h := w.indexer(t, 1)
	in := map[string]any{"name": h["name"], "kind": "torznab", "url": h["url"], "priority": h["priority"], "enabled": true,
		"enableRss": true, "enableSearch": true, "resultLimit": 2}
	expect(t, w.c.do("PUT", "/api/v1/indexers/1", in, nil), http.StatusOK)
	fakes["Pier"].Set(0, 0)
	_, res, _ = w.h.app.Indexers.SearchFilm(context.Background(), indexers.FilmQuery{Title: "Northlight", Year: 2024, TMDbID: 812001})
	for _, r := range res {
		if r.Indexer == "Harbour" && r.Count != 2 {
			t.Errorf("capped indexer returned %d", r.Count)
		}
	}
	var all []map[string]any
	expect(t, w.c.do("POST", "/api/v1/indexers/test-all", nil, &all), http.StatusOK)
	if len(all) != 5 {
		t.Fatalf("test all %v", all)
	}
	for _, r := range all {
		if r["ok"] != true {
			t.Errorf("test all: %v", r)
		}
	}
}

// Cardigann definitions from /config/definitions work through the app:
// added, tested, searched and grabbed (the download is the site's magnet).
func TestCardigannIndexerInApp(t *testing.T) {
	w := newIndexerWorld(t)
	defs := filepath.Join(w.h.dir, "definitions")
	if err := os.MkdirAll(defs, 0o750); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("../../testdata/cardigann/definitions/lantern.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defs, "lantern.yml"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defs, "broken.yml"), []byte("id: broken\nname: Broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile("../../testdata/cardigann/fixtures/lantern/search.html")
	if err != nil {
		t.Fatal(err)
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(page)
	}))
	t.Cleanup(site.Close)
	var list map[string]any
	expect(t, w.c.do("POST", "/api/v1/indexers/definitions/reload", nil, &list), http.StatusOK)
	d := list["definitions"].([]any)
	probs := list["problems"].([]any)
	sources := map[string]string{}
	for _, x := range d {
		m := x.(map[string]any)
		sources[m["id"].(string)] = m["source"].(string)
	}
	// The bundled Prowlarr snapshot plus the owner's folder (lantern).
	if len(d) < 500 || sources["lantern"] != "user" || sources["yts"] != "bundled" || len(probs) != 1 ||
		!strings.Contains(fmt.Sprint(probs[0]), "broken.yml") {
		t.Fatalf("%d definitions, lantern %q, yts %q, problems %v", len(d), sources["lantern"], sources["yts"], probs)
	}
	var ix map[string]any
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": "Lantern", "kind": "cardigann", "definitionId": "lantern",
		"url": site.URL, "priority": 20, "enabled": true, "enableRss": true, "enableSearch": true, "settings": map[string]string{"sort": "seeders"}}, &ix), http.StatusCreated)
	if ix["protocol"] != "torrent" || ix["definition"] != "Lantern" || ix["auth"] != "none" || fmt.Sprint(ix["settings"]) != "map[sort:seeders]" {
		t.Fatalf("created %v", ix)
	}
	cands, res, err := w.h.app.Indexers.SearchFilm(context.Background(), indexers.FilmQuery{Title: "Northlight", Year: 2024})
	if err != nil || len(res) != 1 || res[0].Error != "" || len(cands) != 3 {
		t.Fatalf("search: %v %+v %d", err, res, len(cands))
	}
	_, _, magnet, err := w.h.app.Indexers.Fetch(context.Background(), int64(ix["id"].(float64)), cands[0].DownloadURL)
	if err != nil || !strings.HasPrefix(magnet, "magnet:?xt=urn:btih:1111") {
		t.Fatalf("fetch %q %v", magnet, err)
	}
	stats := w.indexer(t, int64(ix["id"].(float64)))["stats"].(map[string]any)
	if stats["grabsToday"] != float64(1) {
		t.Errorf("grab not counted: %v", stats)
	}
}

// TestJSONIndexerTitlesDecoded is field-notes item 15: The Pirate Bay's
// definition reads the apibay JSON API, whose names carry HTML entities
// ("&ndash;", "&rsquo;"). Every release title is decoded once, centrally,
// whatever the response type, so the music parser can read the artist and
// album. The fixture holds the owner's real release name.
func TestJSONIndexerTitlesDecoded(t *testing.T) {
	w := newIndexerWorld(t)
	defs := filepath.Join(w.h.dir, "definitions")
	if err := os.MkdirAll(defs, 0o750); err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile("../../testdata/cardigann/definitions/apiary.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(defs, "apiary.yml"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile("../../testdata/cardigann/fixtures/apiary/entities.json")
	if err != nil {
		t.Fatal(err)
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	t.Cleanup(site.Close)
	expect(t, w.c.do("POST", "/api/v1/indexers/definitions/reload", nil, nil), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": "Apiary", "kind": "cardigann", "definitionId": "apiary",
		"url": site.URL, "priority": 25, "enabled": true, "enableRss": true, "enableSearch": true}, nil), http.StatusCreated)
	found, res, err := w.h.app.Indexers.Search(context.Background(), newznab.Query{Type: "search", Q: "Sabrina Carpenter"}, indexers.Filter{})
	if err != nil || len(res) != 1 || res[0].Error != "" {
		t.Fatalf("search: %v %+v", err, res)
	}
	titles := map[string]bool{}
	for _, f := range found {
		titles[f.Release.Title] = true
	}
	for _, want := range []string{"Sabrina Carpenter – Man’s Best Friend Pop (2025) 320_kbps Beats⭐", "Glass & Iron S02E05 1080p WEB h264-NTb"} {
		if !titles[want] {
			t.Errorf("want title %q, got %v", want, titles)
		}
	}
	if p := parser.ParseMusic("Sabrina Carpenter – Man’s Best Friend Pop (2025) 320_kbps Beats⭐"); p.Kind != "album" || p.Artist != "Sabrina Carpenter" {
		t.Errorf("decoded title parses as %s %q", p.Kind, p.Artist)
	}
}

// TestFlareSolverrQueue is field notes item 67: EXT, kickasstorrents.to and
// Uindex all went through one FlareSolverr, which solves one page at a
// time, so the third in line ran past the 20 s search budget. With a
// FlareSolverr that answers one request at a time in 12 s and three
// indexers routed through it, none times out: StayArrwhile queues the
// challenges itself (one at a time), and the time an indexer waits in that
// queue isn't counted against it. Times are a tenth of the real ones: 1.2 s
// answers, and each indexer's own timeout at 2 s (the 20 s budget).
func TestFlareSolverrQueue(t *testing.T) {
	w := newIndexerWorld(t)
	fs := testfakes.NewFlareSolverr()
	t.Cleanup(fs.Close)
	fs.OneAtATime = true
	names := []string{"EXT", "Kickass", "Uindex"}
	for i, name := range names {
		ix := testfakes.NewIndexer(true, "k"+name, northlightReleases)
		t.Cleanup(ix.Close)
		ch := &testfakes.Challenge{Next: ix.Handler(), Clearance: fmt.Sprintf("cf-ok-%d", i), UserAgent: "Mozilla/5.0 (FakeBrowser)"}
		site := httptest.NewServer(ch)
		t.Cleanup(site.Close)
		fs.Protect(site.URL, ch)
		opts := map[string]any{"searchTimeoutS": 20, "flaresolverr": map[string]any{"url": fs.URL, "timeoutS": 10, "sessionMin": 30}}
		expect(t, w.c.do("PUT", "/api/v1/indexers/options", opts, nil), http.StatusOK)
		w.addTorznab(t, name, site.URL, "k"+name, map[string]any{"flaresolverr": true, "searchTimeoutS": 2})
	}
	// Saving the options forgets the solved sessions: every indexer meets
	// its challenge again in the search.
	fs.SetDelay(1200 * time.Millisecond)
	expect(t, w.c.do("PUT", "/api/v1/indexers/options", map[string]any{"searchTimeoutS": 20,
		"flaresolverr": map[string]any{"url": fs.URL, "timeoutS": 10, "sessionMin": 30, "slots": 1}}, nil), http.StatusOK)
	calls := fs.CallCount()
	start := time.Now()
	res := w.searchFilm(t)
	took := time.Since(start)
	if fs.CallCount()-calls != 3 {
		t.Fatalf("solves = %d, want one per indexer", fs.CallCount()-calls)
	}
	for _, r := range res {
		if r.Error != "" || r.Count != len(northlightReleases) {
			t.Errorf("%s: %+v (took %s in all)", r.Indexer, r, took)
		}
	}
	if took < 3600*time.Millisecond {
		t.Errorf("the search took %s: the three solves didn't wait their turn", took)
	}
	if fs.MostAtOnce() != 1 {
		t.Errorf("FlareSolverr had %d solves at once, want 1 (StayArrwhile's queue)", fs.MostAtOnce())
	}
	var fsst map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers/flaresolverr", nil, &fsst), http.StatusOK)
	if st := fsst["stats"].(map[string]any); st["queued"] != 0.0 || st["solving"] != 0.0 || fsst["slots"] != 1.0 {
		t.Fatalf("FlareSolverr status after the search: %v", fsst)
	}
	// A per-indexer timeout is saved and shown.
	var list []map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers", nil, &list), http.StatusOK)
	for _, ix := range list {
		if ix["searchTimeoutS"] != 2.0 {
			t.Errorf("%s searchTimeoutS = %v", ix["name"], ix["searchTimeoutS"])
		}
	}
}
