package app_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// fixtureNow is the fixtures' "today": Friday 20 November 2026, 10:58 in
// London (GMT, so also UTC).
var fixtureNow = time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC)

func london(t *testing.T) *time.Location {
	t.Helper()
	l, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// seriesWorld is a film world on the fixture clock, with every schedule
// off so each step runs only when the test says.
type seriesWorld struct {
	*filmWorld
	clock *clock.Fake
}

func newSeriesWorld(t *testing.T, releases []testfakes.Release) *seriesWorld {
	t.Helper()
	return newSeriesWorldWith(t, releases, nil)
}

// newSeriesWorldWith is newSeriesWorld with more options (phase 7's tools).
func newSeriesWorldWith(t *testing.T, releases []testfakes.Release, more func(*app.Options)) *seriesWorld {
	t.Helper()
	fake := clock.NewFake(fixtureNow)
	zone := london(t)
	fw := newFilmWorld(t, releases, func(o *app.Options) {
		o.Clock = fake
		o.Zone = zone
		if more != nil {
			more(o)
		}
	})
	fw.torznab.Now = fake.Now
	w := &seriesWorld{filmWorld: fw, clock: fake}
	var list []map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/schedules", nil, &list), http.StatusOK)
	for _, s := range list {
		if s["manual"] == true {
			continue
		}
		expect(t, w.c.do("PATCH", "/api/v1/system/schedules/"+s["kind"].(string), map[string]any{"intervalS": s["intervalS"], "enabled": false}, nil), http.StatusOK)
	}
	return w
}

// runJob runs a scheduled job now and waits for it to finish.
func (w *seriesWorld) runJob(t *testing.T, kind string) map[string]any {
	t.Helper()
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/system/schedules/"+kind+"/run", nil, &job), http.StatusAccepted)
	id := jsonNum(job["id"].(float64))
	waitFor(t, kind+" to finish", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/jobs/"+id, nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	if job["status"] != "done" {
		t.Fatalf("%s: %v", kind, job)
	}
	return job
}

func (w *seriesWorld) addSeries(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	if _, ok := body["profileId"]; !ok {
		body["profileId"] = w.profiles["HD-1080p"]
	}
	if _, ok := body["monitored"]; !ok {
		body["monitored"] = true
	}
	if _, ok := body["search"]; !ok {
		body["search"] = false
	}
	var sr map[string]any
	expect(t, w.c.do("POST", "/api/v1/series", body, &sr), http.StatusCreated)
	return sr
}

func (w *seriesWorld) episodes(t *testing.T, id float64) map[string]map[string]any {
	t.Helper()
	var eps []map[string]any
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(id)+"/episodes", nil, &eps), http.StatusOK)
	out := map[string]map[string]any{}
	for _, e := range eps {
		out[e["label"].(string)] = e
	}
	return out
}

// TestUndertowAirsGrabbedImported is the phase 4 scenario: Undertow S2E5
// airs at 21:00 → RSS picks up the release after the delay profile →
// grabbed → imported as Undertow (2025)/Season 02/Undertow - S02E05 - Low
// Water [WEBDL-1080p].mkv.
func TestUndertowAirsGrabbedImported(t *testing.T) {
	release := "Undertow.S02E05.Low.Water.1080p.WEB-DL.DDP5.1.H.264-NTb"
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: release, Size: 2300 << 20, Age: 5 * time.Minute, Seeders: 140, TVDbID: 401001},
		{Title: "Undertow.S02E05.720p.HDTV.x264-FGT", Size: 900 << 20, Age: 5 * time.Minute, Seeders: 30},
	})
	t.Parallel()
	w.torznab.Hide(map[int]bool{0: true, 1: true}) // nothing has aired yet

	// A 30-minute torrent delay on the default delay profile.
	var delays []map[string]any
	expect(t, w.c.do("GET", "/api/v1/delay-profiles", nil, &delays), http.StatusOK)
	d := delays[0]
	d["torrentDelayMin"] = 30
	expect(t, w.c.do("PUT", "/api/v1/delay-profiles/"+jsonNum(d["id"].(float64)), d, nil), http.StatusOK)

	// Lookup and add: monitor future episodes, airing Fridays 21:00 London.
	var look []map[string]any
	expect(t, w.c.do("GET", "/api/v1/series/lookup?term=Undertow", nil, &look), http.StatusOK)
	if len(look) != 1 || look[0]["tmdbId"].(float64) != 91001 || look[0]["year"].(float64) != 2025 {
		t.Fatalf("lookup = %v", look)
	}
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "future", "airTime": "21:00"})
	id := sr["id"].(float64)
	if sr["path"] != filepath.ToSlash(filepath.Join(w.media, "tv", "Undertow (2025)")) || sr["timezone"] != "Europe/London" {
		t.Fatalf("series = path %v zone %v", sr["path"], sr["timezone"])
	}
	if sr["episodes"].(float64) != 14 || sr["seriesType"] != "standard" {
		t.Fatalf("series counts = %v episodes, type %v", sr["episodes"], sr["seriesType"])
	}
	eps := w.episodes(t, id)
	e5 := eps["S02E05"]
	if e5["title"] != "Low Water" || e5["monitored"] != true || eps["S02E04"]["monitored"] != false {
		t.Fatalf("monitoring: E5 %v, E4 %v", e5, eps["S02E04"])
	}
	// Item 103: the still TMDB has for the episode reaches the episode list
	// (the row drew an empty box: the answer left it out).
	if e5["stillPath"] != "/s91001-2-5.jpg" {
		t.Fatalf("S2E5 still = %v", e5["stillPath"])
	}
	airs := time.UnixMilli(int64(e5["airDateUtc"].(float64))).In(london(t))
	if airs.Format("2006-01-02 15:04") != "2026-11-20 21:00" {
		t.Fatalf("S2E5 airs %v", airs)
	}
	if e5["state"] != "armed" { // airs tonight: ◷ auto-grab armed
		t.Fatalf("before air the episode is %v", e5["state"])
	}

	// 21:10: it aired and the release appeared; RSS holds it for the delay.
	w.clock.Set(time.Date(2026, 11, 20, 21, 10, 0, 0, time.UTC))
	w.torznab.Hide(nil)
	job := w.runJob(t, "rss_sync")
	if !strings.Contains(job["message"].(string), "0 grabbed") {
		t.Fatalf("first RSS sync = %v", job["message"])
	}
	var q map[string]any
	expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
	pend := q["pending"].([]any)
	if len(pend) != 1 || pend[0].(map[string]any)["title"] != release {
		t.Fatalf("pending = %v", pend)
	}
	if w.qbit.Added() != nil {
		t.Fatalf("grabbed before the delay ended: %v", w.qbit.Added())
	}

	// 21:40: the delay is over; the next RSS sync grabs it.
	w.clock.Set(time.Date(2026, 11, 20, 21, 40, 0, 0, time.UTC))
	job = w.runJob(t, "rss_sync")
	if !strings.Contains(job["message"].(string), "1 grabbed") {
		t.Fatalf("second RSS sync = %v", job["message"])
	}
	if got := w.qbit.Added(); len(got) != 1 {
		t.Fatalf("qBittorrent got %v", got)
	}
	dest := filepath.Join(w.media, "tv", "Undertow (2025)", "Season 02", "Undertow - S02E05 - Low Water [WEBDL-1080p].mkv")
	waitFor(t, "the episode import", 20*time.Second, func() bool { _, err := os.Stat(dest); return err == nil })
	src := filepath.Join(w.downloads, release, release+".mkv")
	di, _ := os.Stat(dest)
	si, err := os.Stat(src)
	if err != nil || !os.SameFile(di, si) {
		t.Fatalf("the import should hardlink the seeding download (%v)", err)
	}
	waitFor(t, "the episode on disk", 5*time.Second, func() bool {
		return w.episodes(t, id)["S02E05"]["state"] == "ondisk"
	})
	var hist []map[string]any
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(id)+"/history", nil, &hist), http.StatusOK)
	if len(hist) < 2 || hist[0]["event"] != "imported" || hist[1]["event"] != "grabbed" || hist[0]["itemTitle"] != "Undertow S02E05" {
		t.Fatalf("history = %v", hist)
	}
	if hist[0]["data"].(map[string]any)["method"] != "hardlink" {
		t.Fatalf("method = %v", hist[0]["data"])
	}
}

// TestHeldReleaseIsDroppedWhenUnmonitored is audit R1-7 (field notes item
// 125): a release the delay profile held was grabbed once the delay ended,
// even after the owner had unmonitored the episode (the RSS sync checks
// monitoring; the held release's second look didn't), and a due release
// that wasn't grabbed stayed in Pending for good. Now it is dropped.
func TestHeldReleaseIsDroppedWhenUnmonitored(t *testing.T) {
	release := "Undertow.S02E05.Low.Water.1080p.WEB-DL.DDP5.1.H.264-NTb"
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: release, Size: 2300 << 20, Age: 5 * time.Minute, Seeders: 140, TVDbID: 401001},
	})
	t.Parallel()
	w.torznab.Hide(map[int]bool{0: true})
	var delays []map[string]any
	expect(t, w.c.do("GET", "/api/v1/delay-profiles", nil, &delays), http.StatusOK)
	d := delays[0]
	d["torrentDelayMin"] = 30
	expect(t, w.c.do("PUT", "/api/v1/delay-profiles/"+jsonNum(d["id"].(float64)), d, nil), http.StatusOK)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "future", "airTime": "21:00"})
	e5 := w.episodes(t, sr["id"].(float64))["S02E05"]

	// 21:10: RSS holds it for the delay.
	w.clock.Set(time.Date(2026, 11, 20, 21, 10, 0, 0, time.UTC))
	w.torznab.Hide(nil)
	w.runJob(t, "rss_sync")
	var q map[string]any
	expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
	if pend := q["pending"].([]any); len(pend) != 1 {
		t.Fatalf("pending = %v", pend)
	}

	// The owner unmonitors the episode; at 21:40 the delay is over.
	expect(t, w.c.do("PUT", "/api/v1/episodes/"+jsonNum(e5["id"].(float64)), map[string]any{"monitored": false}, nil), http.StatusOK)
	w.clock.Set(time.Date(2026, 11, 20, 21, 40, 0, 0, time.UTC))
	job := w.runJob(t, "rss_sync")
	if got := w.qbit.Added(); got != nil {
		t.Fatalf("grabbed for an unmonitored episode: %v (%v)", got, job["message"])
	}
	expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
	if pend := q["pending"].([]any); len(pend) != 0 {
		t.Fatalf("the held release is still pending: %v", pend)
	}
}

// TestPackSearchMarksItsEpisodes is audit D1-2 (field notes item 136): a
// season searched as a pack never marked its episodes searched, so a
// series waiting for packs, with no pack out yet, kept its episodes first
// in the missing search's list and filled every batch for good. A pack
// search now marks each episode it was for.
func TestPackSearchMarksItsEpisodes(t *testing.T) {
	w := newSeriesWorld(t, nil) // nothing on the indexer
	t.Parallel()
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "seasonPack": "prefer"})
	w.runJob(t, "missing_search")
	var unmarked int
	if err := w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM episodes WHERE series_id = ? AND monitored = 1 AND file_id IS NULL
		AND air_date_utc > 0 AND air_date_utc <= ? AND season_number > 0 AND last_search_at = 0`,
		int64(sr["id"].(float64)), fixtureNow.UnixMilli()).Scan(&unmarked); err != nil {
		t.Fatal(err)
	}
	if unmarked != 0 {
		t.Errorf("%d aired episodes still read as never searched after their seasons' pack searches", unmarked)
	}
}
