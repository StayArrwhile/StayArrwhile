package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestDigestRoutedNowhereIsAHealthCheck is field notes item 102: the
// owner's digest is on but routed to no channel, so it has never been
// sent, and only a line beside the test button said so. Now System's health
// checks (and so Needs you) say it isn't sent, with a way to fix it, until
// a channel gets it or the digest is turned off.
func TestDigestRoutedNowhereIsAHealthCheck(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	type check struct{ ID, Title, Detail, Tone, State, Fix, Href string }
	digestCheck := func() *check {
		t.Helper()
		var checks []check
		expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
		for i := range checks {
			if checks[i].ID == "digest" {
				return &checks[i]
			}
		}
		return nil
	}
	if c := digestCheck(); c != nil {
		t.Fatalf("a fresh install has no channel to route it to, so nothing to say, but: %+v", c)
	}
	// Discord set up: it gets the digest by default.
	expect(t, w.c.do("PUT", "/api/v1/notifications/channels/discord", map[string]any{"enabled": true,
		"secrets": map[string]string{"webhookUrl": "https://discord.example/api/webhooks/1/token"}}, nil), http.StatusOK)
	if c := digestCheck(); c != nil {
		t.Fatalf("routed to Discord, but: %+v", c)
	}

	var n struct {
		Routes   []map[string]any `json:"routes"`
		Settings map[string]any   `json:"settings"`
	}
	expect(t, w.c.do("GET", "/api/v1/notifications", nil, &n), http.StatusOK)
	var keep []map[string]any
	for _, r := range n.Routes {
		if r["event"] != "digest" {
			keep = append(keep, r)
		}
	}
	expect(t, w.c.do("PUT", "/api/v1/notifications/routes", map[string]any{"routes": keep}, nil), http.StatusOK)
	c := digestCheck()
	if c == nil || c.Tone != "warn" || c.State != "▲ Not sent" || c.Fix != "Pick a channel" || c.Href != "/settings/notifications#weekly-digest" {
		t.Fatalf("digest on, routed nowhere: %+v", c)
	}

	n.Settings["digest"].(map[string]any)["enabled"] = false
	expect(t, w.c.do("PUT", "/api/v1/notifications/settings", n.Settings, nil), http.StatusOK)
	if c := digestCheck(); c != nil {
		t.Errorf("the digest is off, but: %+v", c)
	}
}

// Item 102: the digest's content, from the real stack. The week's arrivals
// are one line a title, a series' episodes together, in plain quality
// words, and a film the week only upgraded says so.
func TestDigestSaysTheWeekInPlainWords(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	var film, other, sr map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &other), http.StatusCreated)
	expect(t, w.c.do("POST", "/api/v1/series", map[string]any{"tmdbId": 91001, "monitored": true, "search": false}, &sr), http.StatusCreated)
	db := w.h.app.DB.SQL
	now := time.Now().UnixMilli()
	hist := func(kind string, item, series int64, event string, q int) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO history (at, item_kind, item_id, event, source_title, quality_id, data_json, series_id)
			VALUES (?, ?, ?, ?, '', ?, '{}', ?)`, now, kind, item, event, q, series); err != nil {
			t.Fatal(err)
		}
	}
	seriesID := int64(sr["id"].(float64))
	eps := int64s(t, w.h.app.DB, `SELECT id FROM episodes WHERE series_id = ? AND season_number = 1 ORDER BY episode_number LIMIT 3`, seriesID)
	if len(eps) != 3 {
		t.Fatalf("Undertow's season 1 has %d episodes here", len(eps))
	}
	for _, id := range eps {
		hist("episode", id, seriesID, "imported", 3) // WEBDL-1080p
	}
	hist("film", int64(film["id"].(float64)), 0, "imported", 7)   // Bluray-1080p
	hist("film", int64(other["id"].(float64)), 0, "upgraded", 18) // a 2160p

	var d map[string]any
	expect(t, w.c.do("GET", "/api/v1/notifications/digest", nil, &d), http.StatusOK)
	text, _ := d["text"].(string)
	for _, want := range []string{"2 arrived · 1 upgraded", "Undertow · S1E1–3 · 1080p web", "Glass Harbour (2025) · 1080p Blu-ray",
		"Northlight (2024) · now 4K"} {
		if !strings.Contains(text, want) {
			t.Errorf("digest lacks %q:\n%s", want, text)
		}
	}
}
