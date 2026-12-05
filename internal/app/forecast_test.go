package app_test

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/forecast"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

type fcItem struct {
	Kind, Title, Subtitle, Time, State, Tag, Href string
	WarningID                                     int64 `json:"warningId"`
}

type fcDay struct {
	Date                 string
	Series, Films, Music []fcItem
	Warnings             int
}

type stormView struct {
	ID         int64
	Rule       string
	ItemKind   string
	ItemID     int64
	Status     string
	When       string
	Title      string
	Body       string
	Facts      []struct{ K, V string }
	Primary    struct{ Label, Done string }
	Secondary  struct{ Label, Done string }
	Choice     string
	FixedShort string
}

type fcView struct {
	From, To, Zone, Next string
	Days                 []fcDay
	Warnings             []stormView
	Advisories           []struct{ When, Text, Link, Href string }
	Arrivals             int
}

// forecastWorld adds the fixture forecast's series and films.
func forecastWorld(t *testing.T, releases []testfakes.Release) (*seriesWorld, map[string]float64) {
	t.Helper()
	return forecastWorldWith(t, releases, nil)
}

// forecastWorldWith is forecastWorld with more options (phase 9's free space).
func forecastWorldWith(t *testing.T, releases []testfakes.Release, more func(*app.Options)) (*seriesWorld, map[string]float64) {
	t.Helper()
	w := newSeriesWorldWith(t, releases, more)
	ids := map[string]float64{}
	for _, s := range []struct {
		tmdb    int
		name    string
		airTime string
		extra   map[string]any
	}{
		{91001, "Undertow", "21:00", nil},
		{91002, "Paper Planets", "", map[string]any{"monitor": "all"}},
		{91004, "Saltwater Kings", "20:00", nil},
		// The fixture gives US shows their UK broadcast times.
		{91005, "Signal Fires", "21:00", map[string]any{"timezone": "Europe/London"}},
		{91006, "Low Orbit", "22:00", map[string]any{"timezone": "Europe/London"}},
		{91003, "Eleven Bells", "21:00", map[string]any{"seasonPack": "prefer", "profileId": w.profiles["UHD-2160p"]}},
	} {
		body := map[string]any{"tmdbId": s.tmdb, "monitor": "future", "airTime": s.airTime}
		for k, v := range s.extra {
			body[k] = v
		}
		ids[s.name] = w.addSeries(t, body)["id"].(float64)
	}
	for _, f := range []struct {
		tmdb    int
		name    string
		profile string
	}{{812004, "Halcyon Road", "UHD-2160p"}, {812008, "Fathom", "HD-1080p"}} {
		var film map[string]any
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": f.tmdb, "profileId": w.profiles[f.profile], "monitored": true, "search": false}, &film), http.StatusCreated)
		ids[f.name] = film["id"].(float64)
	}
	w.runJob(t, "storm_warnings")
	return w, ids
}

func findItem(items []fcItem, title string) *fcItem {
	for i := range items {
		if items[i].Title == title {
			return &items[i]
		}
	}
	return nil
}

// TestForecastAndICal: the Forecast shows the next 7 days across the
// series, films and music lanes, and the iCal feed validates (RFC 5545).
func TestForecastAndICal(t *testing.T) {
	t.Parallel()
	w, _ := forecastWorld(t, nil)
	var fc fcView
	expect(t, w.c.do("GET", "/api/v1/forecast", nil, &fc), http.StatusOK)
	if fc.From != "2026-11-20" || fc.To != "2026-11-26" || len(fc.Days) != 7 || fc.Zone != "Europe/London" {
		t.Fatalf("window %s – %s (%d days, %s)", fc.From, fc.To, len(fc.Days), fc.Zone)
	}
	for _, d := range fc.Days {
		if d.Series == nil || d.Films == nil || d.Music == nil {
			t.Fatalf("%s is missing a lane", d.Date)
		}
	}
	want := []struct {
		day                    int
		lane, title, sub, time string
		state                  string
	}{
		{0, "series", "Undertow", "S2E5 · Low Water", "21:00", "armed"},
		{0, "series", "Paper Planets", "S1E8 · finale · Landfall", "aired", "aired"},
		{1, "series", "Saltwater Kings", "S2E1 · premiere · High Tide", "20:00", "waiting"},
		{2, "series", "Signal Fires", "S2E9 · Ember", "21:00", "waiting"},
		{3, "series", "Low Orbit", "S1E7 · Deorbit", "22:00", "waiting"},
		{6, "series", "Eleven Bells", "S4E1 · premiere · Toll", "21:00", "warning"},
		{4, "films", "Halcyon Road", "digital release · 2026", "digital", "warning"},
		{6, "films", "Fathom", "digital release · 2026", "digital", "waiting"},
	}
	for _, x := range want {
		d := fc.Days[x.day]
		lane := d.Series
		if x.lane == "films" {
			lane = d.Films
		}
		it := findItem(lane, x.title)
		if it == nil {
			t.Errorf("%s: no %s in the %s lane: %+v", d.Date, x.title, x.lane, lane)
			continue
		}
		if it.Subtitle != x.sub || it.Time != x.time || it.State != x.state {
			t.Errorf("%s %s = %q %q %q, want %q %q %q", d.Date, x.title, it.Subtitle, it.Time, it.State, x.sub, x.time, x.state)
		}
		if !strings.ContainsAny(it.Tag, "●◐○▲✕") {
			t.Errorf("%s: tag %q has no status symbol", x.title, it.Tag)
		}
	}
	if fc.Next != "21:00" || fc.Arrivals < 8 {
		t.Errorf("next %q, arrivals %d", fc.Next, fc.Arrivals)
	}
	if fc.Days[4].Warnings != 1 || fc.Days[6].Warnings != 1 {
		t.Errorf("warnings by day: Tue %d, Thu %d", fc.Days[4].Warnings, fc.Days[6].Warnings)
	}
	// Another week: from Thursday, the window moves.
	var next fcView
	expect(t, w.c.do("GET", "/api/v1/forecast?from=2026-11-27", nil, &next), http.StatusOK)
	if next.From != "2026-11-27" || findItem(next.Days[0].Series, "Undertow") == nil {
		t.Errorf("next week from %s: %+v", next.From, next.Days[0].Series)
	}
	expect(t, w.c.do("GET", "/api/v1/forecast?from=tomorrow", nil, nil), http.StatusUnprocessableEntity)

	// The iCal feed: the address carries the key; without it, 401.
	var feed struct{ URL, Path string }
	expect(t, w.c.do("GET", "/api/v1/forecast/feed", nil, &feed), http.StatusOK)
	if feed.Path != "/feeds/calendar.ics" || !strings.Contains(feed.URL, "?apikey=") {
		t.Fatalf("feed = %+v", feed)
	}
	key := apiKey(t, w.c)
	resp, err := http.Get(w.h.srv.URL + "/feeds/calendar.ics")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("feed without a key = %d", resp.StatusCode)
	}
	resp, err = http.Get(w.h.srv.URL + "/feeds/calendar.ics?apikey=" + key)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/calendar") {
		t.Fatalf("feed = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if probs := forecast.ValidateICal(body); len(probs) > 0 {
		t.Fatalf("the iCal feed isn't valid RFC 5545:\n%s\n---\n%s", strings.Join(probs, "\n"), body)
	}
	ics := string(body)
	for _, s := range []string{
		"SUMMARY:Undertow - 2x05 - Low Water\r\n", "DTSTART:20261120T210000Z\r\n", "DTEND:20261120T215200Z\r\n",
		"UID:episode-", "SUMMARY:Halcyon Road (digital release)\r\n", "DTSTART;VALUE=DATE:20261124\r\n", "LOCATION:Harbour One\r\n",
	} {
		if !strings.Contains(ics, s) {
			t.Errorf("feed lacks %q", s)
		}
	}
	if strings.Contains(w.h.logs.String(), key) {
		t.Fatal("the API key from the feed address was logged")
	}
}

// TestStormWarningFixes: the two first rules warn ahead of time, and their
// one-click fixes work: a temporary profile override lets Halcyon Road take
// 1080p on its digital day (4K stays the cutoff), and "episodes, then the
// pack" lets Eleven Bells take its S4 premiere; undo puts things back.
func TestStormWarningFixes(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "Halcyon.Road.2026.1080p.WEB-DL.DDP5.1.H.264-FLUX", Size: 6 << 30, Age: 2 * time.Hour, Seeders: 80, TMDbID: 812004},
		{Title: "Eleven.Bells.S04E01.Toll.2160p.WEB-DL.DDP5.1.HDR.H.265-FLUX", Size: 9 << 30, Age: 30 * time.Minute, Seeders: 60},
	}
	w, ids := forecastWorld(t, rels)
	var fc fcView
	expect(t, w.c.do("GET", "/api/v1/forecast", nil, &fc), http.StatusOK)
	if len(fc.Warnings) != 2 {
		t.Fatalf("warnings = %+v", fc.Warnings)
	}
	byRule := map[string]stormView{}
	for _, x := range fc.Warnings {
		byRule[x.Rule] = x
	}
	hal, bells := byRule["uhd_day_one"], byRule["pack_while_airing"]
	if hal.Title != "Halcyon Road" || hal.When != "Tue 24 Nov · digital release" || hal.Status != "open" ||
		hal.Primary.Label != "Accept 1080p, upgrade to 4K later" || hal.Secondary.Label != "Keep waiting for 4K" {
		t.Fatalf("Halcyon Road warning = %+v", hal)
	}
	if bells.Title != "Eleven Bells S4" || bells.When != "Thu 26 Nov · season premiere" || bells.Primary.Label != "Grab weekly, replace with pack later" {
		t.Fatalf("Eleven Bells warning = %+v", bells)
	}
	if !strings.Contains(bells.Body, "won't exist until the season ends on 14 Jan") {
		t.Errorf("Eleven Bells body = %q", bells.Body)
	}

	// Before the fix, the 1080p release on day one is rejected.
	filmID := jsonNum(ids["Halcyon Road"])
	w.clock.Set(time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC))
	var res struct {
		Decisions []struct {
			Candidate  struct{ Title string }
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+filmID+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions) != 1 || len(res.Decisions[0].Rejections) == 0 || res.Decisions[0].Rejections[0].Code != "quality_not_allowed" {
		t.Fatalf("before the fix: %+v", res.Decisions)
	}

	// Fix: the override allows 1080p; the warning shows as fixed.
	var fixed stormView
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(hal.ID))+"/fix", map[string]any{"choice": "primary"}, &fixed), http.StatusOK)
	if fixed.Status != "fixed" || fixed.Choice != "primary" {
		t.Fatalf("after the fix: %+v", fixed)
	}
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(hal.ID))+"/fix", map[string]any{"choice": "primary"}, nil), http.StatusConflict)
	expect(t, w.c.do("GET", "/api/v1/films/"+filmID+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions[0].Rejections) != 0 {
		t.Fatalf("after the fix the 1080p release should be accepted: %+v", res.Decisions[0].Rejections)
	}
	// The cutoff is still 4K: once a 1080p file is in, upgrades go on.
	var film map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+filmID, nil, &film), http.StatusOK)
	if film["profileName"] != "UHD-2160p" {
		t.Fatalf("the film's own profile changed: %v", film["profileName"])
	}
	expect(t, w.c.do("GET", "/api/v1/forecast?from=2026-11-20", nil, &fc), http.StatusOK)
	if it := findItem(fc.Days[4].Films, "Halcyon Road"); it == nil || it.State != "fixed" || it.Tag != "● 1080p first, upgrade later" {
		t.Fatalf("lane after the fix: %+v", it)
	}
	// Undo: the 1080p release is refused again and the warning is open.
	var undone stormView
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(hal.ID))+"/undo", nil, &undone), http.StatusOK)
	if undone.Status != "open" {
		t.Fatalf("after undo: %+v", undone)
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+filmID+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions[0].Rejections) == 0 {
		t.Fatal("after undo the 1080p release should be rejected again")
	}

	// Eleven Bells: on premiere night the single episode is held back for
	// a pack that won't exist…
	w.clock.Set(time.Date(2026, 11, 26, 21, 40, 0, 0, time.UTC))
	seriesID := jsonNum(ids["Eleven Bells"])
	eps := w.episodes(t, ids["Eleven Bells"])
	var sres struct {
		Decisions []struct {
			Candidate  struct{ Title string }
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/series/"+seriesID+"/releases?episodeId="+jsonNum(eps["S04E01"]["id"].(float64)), nil, &sres), http.StatusOK)
	if len(sres.Decisions) != 1 || len(sres.Decisions[0].Rejections) != 1 ||
		sres.Decisions[0].Rejections[0].Message != "S04E01 on its own, but this series waits for season packs" {
		t.Fatalf("before the fix: %+v", sres.Decisions)
	}
	// …the fix takes episodes weekly, and RSS grabs the premiere.
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(bells.ID))+"/fix", map[string]any{"choice": "primary"}, &fixed), http.StatusOK)
	var sr map[string]any
	expect(t, w.c.do("GET", "/api/v1/series/"+seriesID, nil, &sr), http.StatusOK)
	if sr["episodesThenPack"].(float64) != 4 || sr["seasonPack"] != "prefer" {
		t.Fatalf("series after the fix: then-pack %v, packs %v", sr["episodesThenPack"], sr["seasonPack"])
	}
	job := w.runJob(t, "rss_sync")
	if !strings.Contains(job["message"].(string), "1 grabbed") {
		t.Fatalf("RSS after the fix: %v", job["message"])
	}
	// The secondary choice keeps things as they are, and can be undone.
	var kept stormView
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(hal.ID))+"/fix", map[string]any{"choice": "secondary"}, &kept), http.StatusOK)
	if kept.Status != "dismissed" || kept.Choice != "secondary" {
		t.Fatalf("keep waiting: %+v", kept)
	}
}
