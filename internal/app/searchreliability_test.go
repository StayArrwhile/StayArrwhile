package app_test

// v0.2.5: automatic searches missed releases a manual search found
// (field notes items 47 to 52). Case A: a season searched as a pack, with
// the packs all rejected, never looked for the missing episodes one by
// one. Case B: one timeout rested both TV indexers for five minutes, so
// the rest of a "Search wanted" batch searched nothing.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Case A, exactly: 8 aired, 4 on disk at WEBDL-2160p with the cutoff at
// Bluray-1080p ("Any"), so the season is searched as a pack. The season
// query lists only packs, and every pack is rejected (cutoff already met
// for the episodes on disk). The four missing episodes are then searched
// one by one in the same run, and their singles are grabbed.
func TestSeasonPackFallsBackToEpisodes(t *testing.T) {
	const show = "Paper.Planets"
	var rels []testfakes.Release
	for _, g := range []string{"NTb", "FLUX", "SMURF", "CAKES"} {
		rels = append(rels, testfakes.Release{Title: show + ".S01.1080p.WEB-DL.DDP5.1.H.264-" + g, Size: 8 * 900 << 20,
			Age: 48 * time.Hour, Seeders: 40, TVDbID: 401002})
	}
	missing := []int{4, 5, 7, 8}
	for _, e := range missing {
		rels = append(rels, testfakes.Release{Title: fmt.Sprintf("%s.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-NTb", show, e), Size: 900 << 20,
			Age: 24 * time.Hour, Seeders: 30, TVDbID: 401002})
	}
	w := newSeriesWorld(t, rels)
	w.torznab.SeasonPacksOnly = true
	t.Parallel()
	ctx := context.Background()

	sr := w.addSeries(t, map[string]any{"tmdbId": 91002, "monitor": "all", "profileId": w.profiles["Any"]})
	id := int64(sr["id"].(float64))
	w.clock.Set(time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)) // all 8 have aired

	eps, err := w.h.app.DB.Q.ListEpisodes(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range eps {
		if e.SeasonNumber != 1 || slices.Contains(missing, int(e.EpisodeNumber)) {
			continue
		}
		mf, err := w.h.app.DB.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "episode", ItemID: id,
			Path: fmt.Sprintf("%s/tv/Paper Planets (2026)/Season 01/Paper Planets - S01E%02d [WEBDL-2160p].mkv", w.media, e.EpisodeNumber),
			Size: 4 << 30, QualityID: int64(quality.WEBDL2160p.ID), LanguagesJson: "[]", MediainfoJson: "{}", DateAdded: fixtureNow.UnixMilli()})
		if err != nil {
			t.Fatal(err)
		}
		if err := w.h.app.DB.Q.SetEpisodeFile(ctx, dbgen.SetEpisodeFileParams{ID: e.ID, FileID: &mf.ID}); err != nil {
			t.Fatal(err)
		}
	}

	res, err := w.h.app.Acquire.AutoSeries(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Plan) == 0 || !strings.HasPrefix(res.Plan[0], "Season 1 as a pack (4 of 8 aired episodes missing)") {
		t.Errorf("plan %q: Case A searches the season as a pack first", res.Plan)
	}
	var want []string
	for _, e := range missing {
		want = append(want, fmt.Sprintf("%s.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-NTb", show, e))
	}
	got := append([]string(nil), w.qbit.Added()...)
	sort.Strings(got)
	if !slices.Equal(got, want) {
		t.Fatalf("grabbed %v\nwant the four singles %v (result %+v)", got, want, res)
	}
	if len(res.Grabbed) != 4 {
		t.Errorf("result says grabbed %v", res.Grabbed)
	}
	// The plan says the fallback happened.
	if !strings.Contains(strings.Join(res.Plan, ", "), "then 4 episodes one by one") {
		t.Errorf("plan %q doesn't name the episode fallback", res.Plan)
	}
}

// A pack that is grabbed covers its episodes: no single is searched or
// grabbed for them (no overlap), and a series that waits for packs
// ("prefer") never falls back to singles.
func TestSeasonPackGrabbedNoFallback(t *testing.T) {
	const show = "Paper.Planets"
	rels := []testfakes.Release{
		{Title: show + ".S01.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 8 * 900 << 20, Age: 48 * time.Hour, Seeders: 40, TVDbID: 401002},
		{Title: show + ".S01E04.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 900 << 20, Age: 24 * time.Hour, Seeders: 30, TVDbID: 401002},
	}
	w := newSeriesWorld(t, rels)
	w.torznab.SeasonPacksOnly = true
	t.Parallel()
	ctx := context.Background()
	sr := w.addSeries(t, map[string]any{"tmdbId": 91002, "monitor": "all", "profileId": w.profiles["Any"]})
	id := int64(sr["id"].(float64))
	w.clock.Set(time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC))
	before := w.torznab.QueryCount()
	res, err := w.h.app.Acquire.AutoSeries(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.qbit.Added(); len(got) != 1 || got[0] != rels[0].Title {
		t.Fatalf("grabbed %v, want only the pack (%+v)", got, res)
	}
	searches := 0
	for _, q := range w.torznab.QueryLog()[before:] {
		if strings.Contains(q, "t=tvsearch") {
			searches++
		}
	}
	if searches != 1 {
		t.Errorf("%d searches; a grabbed pack needs no episode searches", searches)
	}
}

// filmRels lists one good release of each film on an indexer.
var filmRels = []testfakes.Release{
	{Title: "Northlight.2024.1080p.BluRay.x264-SPARKS", Size: 12 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
	{Title: "Glass.Harbour.2025.1080p.BluRay.x264-SPARKS", Size: 11 << 30, Age: 72 * time.Hour, Seeders: 80, TMDbID: 812002},
	{Title: "Kestrel.2024.1080p.BluRay.x264-SPARKS", Size: 13 << 30, Age: 72 * time.Hour, Seeders: 70, TMDbID: 812003},
}

func (w *filmWorld) addFilm(t *testing.T, tmdb int) int64 {
	t.Helper()
	var f map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": tmdb, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": false}, &f), http.StatusCreated)
	return int64(f["id"].(float64))
}

func filmNote(t *testing.T, w *filmWorld, id int64) string {
	t.Helper()
	var note string
	if err := w.h.app.DB.SQL.QueryRowContext(context.Background(), `SELECT last_search_note FROM films WHERE id = ?`, id).Scan(&note); err != nil {
		t.Fatal(err)
	}
	return note
}

// queuedSearch returns the queued film_search for a film, if any.
func queuedSearch(t *testing.T, w *filmWorld, id int64) (runAfter int64, ok bool) {
	t.Helper()
	err := w.h.app.DB.SQL.QueryRowContext(context.Background(),
		`SELECT run_after FROM jobs WHERE kind = 'film_search' AND status = 'queued' AND args_json LIKE ?`, fmt.Sprintf(`{"filmId":%d,"retry":%%`, id)).Scan(&runAfter)
	return runAfter, err == nil
}

// Case B: both indexers time out on one query (the shared deadline). Every
// later film in the batch still searches both and is grabbed; the indexers
// show "failing" with the error but don't rest; the film that missed out
// says so in plain words and is searched again on its own.
func TestOneTimeoutDoesNotRestIndexers(t *testing.T) {
	w := newFilmWorld(t, filmRels, nil)
	t.Parallel()
	bay := testfakes.NewIndexer(true, "bay-key", filmRels)
	t.Cleanup(bay.Close)
	ix := &indexerWorld{h: w.h, c: w.c}
	bayID := ix.addTorznab(t, "Bay", bay.URL, "bay-key", nil)
	expect(t, w.c.do("PUT", "/api/v1/indexers/options", map[string]any{"searchTimeoutS": 2,
		"flaresolverr": map[string]any{"url": "", "timeoutS": 60, "sessionMin": 30}}, nil), http.StatusOK)
	ids := []int64{w.addFilm(t, 812001), w.addFilm(t, 812002), w.addFilm(t, 812003)}

	// Both take the first film's query and never answer. The fakes close
	// every connection after answering, so the query that hangs went out on
	// a new connection and isn't tried again (TestDeadKeptAliveConnection
	// Retried in httpx covers the kept-alive case).
	for _, f := range []*testfakes.Indexer{w.torznab, bay} {
		f.Config.SetKeepAlivesEnabled(false)
		f.HangNext(1)
	}
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/search/wanted", map[string]any{"kind": "film", "ids": ids}, &job), http.StatusAccepted)
	job = waitJob(t, w.c, job)
	if msg := job["message"].(string); msg != "Searched 3 wanted films · 2 grabbed" {
		t.Errorf("job message %q", msg)
	}
	if got := w.qbit.Added(); len(got) != 2 || !slices.Contains(got, filmRels[1].Title) || !slices.Contains(got, filmRels[2].Title) {
		t.Fatalf("grabbed %v: one timeout mustn't stop the rest of the batch", got)
	}
	for _, id := range []int64{1, bayID} {
		st := status(ix.indexer(t, id))
		if st["state"] != "healthy" || st["disabledUntil"] != float64(0) || st["failures"] != float64(0) {
			t.Errorf("indexer %d after one timeout then successes: %v", id, st)
		}
	}
	// The film that missed out says why, and is searched again on its own.
	note := filmNote(t, w, ids[0])
	if !strings.HasPrefix(note, "searched 0 of 2 indexers · Bay didn't answer · Lighthouse didn't answer · searching again at ") {
		t.Errorf("note %q", note)
	}
	if at, ok := queuedSearch(t, w, ids[0]); !ok || at <= time.Now().UnixMilli() {
		t.Errorf("no later film_search queued for the film that missed out (run_after %d)", at)
	}
	for _, id := range ids[1:] {
		if _, ok := queuedSearch(t, w, id); ok {
			t.Errorf("film %d was grabbed, yet a search is queued again", id)
		}
	}
}

// The back-off rule: one or two failures in a row show "failing" with the
// last error and keep the indexer in searches; the third rests it for 5
// minutes (then 15, 45 … as before); a success resets the count. A 429
// still rests at once.
func TestBackoffAfterThreeFailuresInARow(t *testing.T) {
	w := newIndexerWorld(t)
	t.Parallel()
	bw := testfakes.NewIndexer(true, "bw-key", northlightReleases)
	t.Cleanup(bw.Close)
	id := w.addTorznab(t, "Breakwater", bw.URL, "bw-key", nil)

	fail := func(n int) {
		bw.FailNextWith(n, http.StatusBadGateway)
		for i := 0; i < n; i++ {
			w.searchFilm(t)
		}
	}
	fail(2)
	st := status(w.indexer(t, id))
	if st["state"] != "failing" || st["failures"] != float64(2) || st["disabledUntil"] != float64(0) ||
		!strings.Contains(st["lastError"].(string), "server error") {
		t.Fatalf("after two failures: %v", st)
	}
	// Still searched while failing.
	if res := w.searchFilm(t); len(res) != 1 || res[0].Skipped != "" || res[0].Error != "" || res[0].Count == 0 {
		t.Fatalf("a failing indexer is still searched: %+v", res)
	}
	if st = status(w.indexer(t, id)); st["state"] != "healthy" || st["failures"] != float64(0) {
		t.Fatalf("a success resets the count: %v", st)
	}
	start := time.Now()
	fail(3)
	st = status(w.indexer(t, id))
	if st["state"] != "backoff" || st["reason"] != "error" {
		t.Fatalf("after three failures in a row: %v", st)
	}
	if d := time.UnixMilli(int64(st["disabledUntil"].(float64))).Sub(start); d < 4*time.Minute || d > 6*time.Minute {
		t.Errorf("rests %s after the third failure, want 5 min", d)
	}
	res := w.searchFilm(t)
	if len(res) != 1 || !strings.HasPrefix(res[0].Skipped, "Indexer Breakwater is resting after errors until ") {
		t.Errorf("resting indexer: %+v", res)
	}

	// A 429 rests at once.
	sea := testfakes.NewIndexer(true, "s-key", northlightReleases)
	t.Cleanup(sea.Close)
	sid := w.addTorznab(t, "Seawall", sea.URL, "s-key", nil)
	sea.Set(http.StatusTooManyRequests, 0)
	w.searchFilm(t)
	if st := status(w.indexer(t, sid)); st["state"] != "backoff" || st["reason"] != "rate_limited" {
		t.Errorf("after one 429: %v", st)
	}
}

// Item 3, measured: three search jobs and an RSS sync at once against two
// public-site fakes answering in 3 s (their real average), through the
// shared per-indexer limiter (1 a second, burst 2), all answer well within
// the 20 s timeout: the limiter adds at most about 2 s.
func TestThreeSearchesAndRSSAtRealLatency(t *testing.T) {
	if testing.Short() {
		t.Skip("takes about 6 s")
	}
	w := newIndexerWorld(t)
	t.Parallel()
	var fakes []*testfakes.Indexer
	for _, n := range []string{"Lime", "Bay"} {
		f := testfakes.NewIndexer(true, "k-"+n, northlightReleases)
		t.Cleanup(f.Close)
		fakes = append(fakes, f)
		w.addTorznab(t, n, f.URL, "k-"+n, nil)
	}
	for _, f := range fakes {
		f.Set(0, 3*time.Second)
	}
	type out struct {
		took time.Duration
		res  []indexers.Result
		err  error
		rss  bool
	}
	ch := make(chan out, 4)
	start := time.Now()
	for i := 0; i < 3; i++ {
		go func() {
			_, res, err := w.h.app.Indexers.SearchFilm(context.Background(), indexers.FilmQuery{Title: "Northlight", Year: 2024, TMDbID: 812001})
			ch <- out{time.Since(start), res, err, false}
		}()
	}
	go func() {
		feeds, err := w.h.app.Indexers.RSS(context.Background())
		var res []indexers.Result
		for _, f := range feeds {
			if f.Err != nil {
				res = append(res, indexers.Result{Indexer: f.Indexer, Error: f.Err.Error()})
			}
		}
		ch <- out{time.Since(start), res, err, true}
	}()
	var slowest, rss time.Duration
	for i := 0; i < 4; i++ {
		o := <-ch
		if o.err != nil {
			t.Fatal(o.err)
		}
		for _, r := range o.res {
			if r.Error != "" || r.Skipped != "" {
				t.Errorf("%s: %+v", r.Indexer, r)
			}
		}
		if o.rss {
			rss = o.took
		} else {
			slowest = max(slowest, o.took)
		}
	}
	// 4 requests per indexer: 2 at once (the burst), then 1 a second. RSS
	// reads the indexers one after another, so it takes about twice as long.
	if slowest > 7*time.Second || rss > 10*time.Second {
		t.Errorf("slowest search finished after %s, RSS after %s", slowest, rss)
	}
	t.Logf("3 searches + RSS, 2 indexers at 3 s each: slowest search %s, RSS %s", slowest, rss)
}

// "Slow" starts at 5 s: public trackers at 3 s are healthy.
func TestSlowStartsAtFiveSeconds(t *testing.T) {
	w := newIndexerWorld(t)
	t.Parallel()
	f := testfakes.NewIndexer(true, "k", northlightReleases)
	t.Cleanup(f.Close)
	id := w.addTorznab(t, "Lime", f.URL, "k", nil)
	w.searchFilm(t) // gives it a status row
	set := func(ms int) string {
		if _, err := w.h.app.DB.SQL.ExecContext(context.Background(), `UPDATE indexer_status SET avg_ms = ? WHERE indexer_id = ?`, ms, id); err != nil {
			t.Fatal(err)
		}
		return status(w.indexer(t, id))["state"].(string)
	}
	if got := set(3200); got != "healthy" {
		t.Errorf("3.2 s: %s", got)
	}
	if got := set(indexers.SlowMs); got != "slow" {
		t.Errorf("%d ms: %s", indexers.SlowMs, got)
	}
	if indexers.SlowMs != 5000 {
		t.Errorf("SlowMs %d", indexers.SlowMs)
	}
}

// Item 6: an indexer routed through FlareSolverr while FlareSolverr
// refuses connections. A page without a browser check is still read
// directly; one behind a check fails in plain words, without resting the
// indexer at once, and Health names what is affected and what to do.
func TestFlareSolverrUnreachable(t *testing.T) {
	w := newIndexerWorld(t)
	t.Parallel()
	goneURL := testfakes.RefusedURL(t) // refuses connections

	// A site without a browser check: read directly, FlareSolverr unused.
	direct := testfakes.NewIndexer(true, "d-key", northlightReleases)
	t.Cleanup(direct.Close)
	expect(t, w.c.do("PUT", "/api/v1/indexers/options", map[string]any{"searchTimeoutS": 20,
		"flaresolverr": map[string]any{"url": goneURL, "timeoutS": 10, "sessionMin": 30}}, nil), http.StatusOK)
	did := w.addTorznab(t, "Harbour", direct.URL, "d-key", map[string]any{"flaresolverr": true})
	res := w.searchFilm(t)
	if len(res) != 1 || res[0].Error != "" || res[0].Count != len(northlightReleases) {
		t.Fatalf("direct read with FlareSolverr down: %+v", res)
	}

	// A site behind a check: added while it answered, then it starts checking.
	ix := testfakes.NewIndexer(true, "y-key", northlightReleases)
	t.Cleanup(ix.Close)
	ch := &testfakes.Challenge{Next: ix.Handler(), Clearance: "never", UserAgent: "nobody"}
	var checking atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if checking.Load() {
			ch.ServeHTTP(rw, r)
			return
		}
		ix.Handler().ServeHTTP(rw, r)
	}))
	t.Cleanup(site.Close)
	yid := w.addTorznab(t, "Yarrow", site.URL, "y-key", map[string]any{"flaresolverr": true})
	checking.Store(true)
	res = w.searchFilm(t)
	want := "Yarrow needs FlareSolverr to get past the site's browser check, but FlareSolverr at " + goneURL +
		" isn't answering (connection refused): start FlareSolverr, or check its address under Settings · Indexers"
	var yarrow, harbour indexers.Result
	for _, r := range res {
		switch r.Indexer {
		case "Yarrow":
			yarrow = r
		case "Harbour":
			harbour = r
		}
	}
	if yarrow.Error != want || harbour.Error != "" || harbour.Count == 0 || harbour.IndexerID != did {
		t.Fatalf("challenge with FlareSolverr down: %+v\nwant %q", res, want)
	}
	st := status(w.indexer(t, yid))
	if st["state"] != "failing" || st["reason"] != "challenge" || st["disabledUntil"] != float64(0) {
		t.Errorf("status after one failure: %v", st)
	}
	var health []map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &health), http.StatusOK)
	var fs map[string]any
	for _, h := range health {
		if h["id"] == "flaresolverr" {
			fs = h
		}
	}
	if fs == nil || fs["state"] != "▲ Not answering" || fs["tone"] != "warn" ||
		!strings.Contains(fs["detail"].(string), "isn't answering at "+goneURL) ||
		!strings.Contains(fs["detail"].(string), "Affects Harbour and Yarrow") ||
		!strings.Contains(fs["detail"].(string), "Start FlareSolverr") {
		t.Errorf("FlareSolverr health: %v", fs)
	}
}

// A series search that couldn't ask its indexer says so in the series'
// note, and the episodes still missing are searched again on their own
// once the indexer can be asked (here: 5 minutes after a 429 of 30 s).
func TestSeriesGapNoteAndRetry(t *testing.T) {
	w := newSeriesWorld(t, nil)
	t.Parallel()
	ctx := context.Background()
	sr := w.addSeries(t, map[string]any{"tmdbId": 91002, "monitor": "all", "profileId": w.profiles["Any"]})
	id := int64(sr["id"].(float64))
	w.clock.Set(time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC))
	w.torznab.FailNextWith(1, http.StatusTooManyRequests)
	res, err := w.h.app.Acquire.AutoSeries(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	var note string
	if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT last_search_note FROM series WHERE id = ?`, id).Scan(&note); err != nil {
		t.Fatal(err)
	}
	const want = "searched 0 of 1 indexers · Lighthouse is rate-limiting us · searching again at "
	if !strings.HasPrefix(note, want) || !strings.Contains(res.Reason, want) {
		t.Errorf("note %q\nreason %q", note, res.Reason)
	}
	if strings.Contains(strings.Join(res.Plan, ", "), "one by one") {
		t.Errorf("plan %q: no fallback when no indexer could be asked", res.Plan)
	}
	var args string
	var runAfter int64
	if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT args_json, run_after FROM jobs WHERE kind = 'episode_search' AND status = 'queued'`).Scan(&args, &runAfter); err != nil {
		t.Fatalf("no episode search queued again: %v", err)
	}
	wantAt := w.clock.Now().Add(5*time.Minute + 30*time.Second)
	if d := time.UnixMilli(runAfter).Sub(wantAt); d < -2*time.Second || d > 2*time.Second || !strings.Contains(args, `"retry":`) ||
		!strings.Contains(args, fmt.Sprintf(`"seriesId":%d`, id)) || strings.Count(args, ",")-1 < 8 {
		t.Errorf("queued %s at %s, want the 8 missing episodes at %s", args, time.UnixMilli(runAfter).UTC(), wantAt)
	}
}

// Retries run after every other search job, and at most 25 wait at once:
// past that the note says what was missed but promises no time, and the
// next missing search covers the film (an indexer back from a long rest
// isn't met by a pile of searches all at once).
func TestRetriesCappedAndLast(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	t.Parallel()
	ctx := context.Background()
	ids := []int64{w.addFilm(t, 812001), w.addFilm(t, 812002)}

	w.torznab.FailNextWith(1, http.StatusTooManyRequests)
	if _, err := w.h.app.Acquire.Auto(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	var prio int64
	if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT priority FROM jobs WHERE kind = 'film_search' AND args_json LIKE '%"retry":%'`).Scan(&prio); err != nil || prio != -1 {
		t.Fatalf("retry priority %d (%v), want -1: after any other search job", prio, err)
	}
	for i := 1; i < acquire.MaxQueuedRetries; i++ {
		if _, _, err := w.h.app.Jobs.Enqueue(ctx, "film_search", map[string]any{"filmId": 999, "retry": i},
			jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, RunAfter: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	w.c.do("POST", "/api/v1/indexers/1/retry", nil, nil) // lift the 429's back-off
	w.torznab.FailNextWith(1, http.StatusTooManyRequests)
	if _, err := w.h.app.Acquire.Auto(ctx, ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, ok := queuedSearch(t, w, ids[1]); ok {
		t.Error("a 26th retry was queued")
	}
	if note := filmNote(t, w, ids[1]); note != "searched 0 of 1 indexers · Lighthouse is rate-limiting us" {
		t.Errorf("note %q: no time promised when nothing was queued", note)
	}
}
