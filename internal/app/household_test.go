package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// householdWorld is a filmWorld plus fake Jellyfin, plex.tv + Plex, SMTP
// and webhooks, on the fixture clock (Friday 20 November 2026, 10:58).
type householdWorld struct {
	*filmWorld
	jf    *testfakes.Jellyfin
	plex  *testfakes.Plex
	smtp  *testfakes.SMTP
	hooks *testfakes.Hooks
	jfID  int64
}

var saltmarshReleases = []testfakes.Release{
	{Title: "Saltmarsh.2026.1080p.BluRay.x264-SPARKS", Size: 9 << 30, Age: 40 * time.Hour, Seeders: 80, TMDbID: 812010},
	{Title: "Little.Thunder.2025.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 4 << 30, Age: 300 * time.Hour, Seeders: 30, TMDbID: 812011},
	{Title: "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", Size: 11 << 30, Age: 50 * time.Hour, Seeders: 90, TMDbID: 812002},
}

func newHouseholdWorld(t *testing.T) *householdWorld {
	t.Helper()
	hw := &householdWorld{
		jf: testfakes.NewJellyfin("jf-api-key-0123456789abcdef"), plex: testfakes.NewPlex(),
		smtp: testfakes.NewSMTP("stayarr@home.lan", "smtp-pass-0123"), hooks: testfakes.NewHooks(),
	}
	t.Cleanup(hw.jf.Close)
	t.Cleanup(hw.plex.Close)
	t.Cleanup(hw.smtp.Close)
	t.Cleanup(hw.hooks.Close)
	hw.filmWorld = newFilmWorld(t, saltmarshReleases, func(o *app.Options) {
		o.Clock = clock.NewOffset(time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
		o.PlexTVURL, o.PlexDiscoverURL, o.PlexAuthURL = hw.plex.TV.URL, hw.plex.TV.URL, hw.plex.TV.URL+"/auth"
		o.SMTPRootCAs = hw.smtp.CertPool()
	})
	var srv map[string]any
	expect(t, hw.c.do("POST", "/api/v1/mediaservers/jellyfin", map[string]any{"url": hw.jf.URL, "apiKey": hw.jf.APIKey}, &srv), http.StatusCreated)
	hw.jfID = int64(srv["id"].(float64))
	expect(t, hw.c.do("PUT", "/api/v1/notifications/channels/email", map[string]any{"enabled": true,
		"settings": map[string]any{"host": hw.smtp.Host, "port": hw.smtp.Port, "security": "starttls", "username": "stayarr@home.lan",
			"from": "stayarr@home.lan", "to": "owner@home.lan"},
		"secrets": map[string]string{"password": "smtp-pass-0123"}}, nil), http.StatusOK)
	expect(t, hw.c.do("PUT", "/api/v1/notifications/channels/discord", map[string]any{"enabled": true,
		"secrets": map[string]string{"webhookUrl": hw.hooks.URL + "/api/webhooks/7/discord-secret"}}, nil), http.StatusOK)
	return hw
}

// member invites someone and signs them in; it returns their client and id.
func (hw *householdWorld) member(t *testing.T, name, role, jfUser string) (*client, int64) {
	t.Helper()
	var u map[string]any
	username := strings.ToLower(name)
	expect(t, hw.c.do("POST", "/api/v1/users", map[string]any{"displayName": name, "username": username, "email": username + "@home.lan",
		"role": role, "password": "a long local password " + username}, &u), http.StatusCreated)
	id := int64(u["id"].(float64))
	if jfUser != "" {
		var jfID string
		for _, x := range hw.jf.Users {
			if x.Name == jfUser {
				jfID = x.ID
			}
		}
		expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/users/%d/links", id), map[string]any{"serverId": hw.jfID, "externalId": jfID}, nil), http.StatusOK)
	}
	c := hw.h.client()
	expect(t, c.do("POST", "/api/v1/auth/login", map[string]any{"username": username, "password": "a long local password " + username}, nil), http.StatusOK)
	return c, id
}

func quotaOf(u map[string]any, kind string) (limit, used int) {
	for _, q := range u["quotas"].([]any) {
		m := q.(map[string]any)
		if m["kind"] == kind {
			return int(m["limit"].(float64)), int(m["used"].(float64))
		}
	}
	return -2, -2
}

// runJob runs a schedule now and waits for its job to finish.
func runJob(t *testing.T, c *client, kind string) map[string]any {
	t.Helper()
	var j map[string]any
	expect(t, c.do("POST", "/api/v1/system/schedules/"+kind+"/run", nil, &j), http.StatusAccepted)
	id := int64(j["id"].(float64))
	waitFor(t, kind+" to finish", 20*time.Second, func() bool {
		c.do("GET", fmt.Sprintf("/api/v1/system/jobs/%d", id), nil, &j)
		return j["status"] == "done" || j["status"] == "failed"
	})
	if j["status"] != "done" {
		t.Fatalf("%s: %v", kind, j)
	}
	return j
}

// TestMemberRequestsWithinQuotaAndNoAdmin (checklist item 4): Sam can
// request, sees his quota, and every admin API answers 403.
func TestMemberRequestsWithinQuotaAndNoAdmin(t *testing.T) {
	hw := newHouseholdWorld(t)
	sam, samID := hw.member(t, "Sam", "member", "sam")
	var me map[string]any
	expect(t, sam.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	if lim, used := quotaOf(me, "film"); lim != 3 || used != 0 {
		t.Fatalf("film quota %d/%d", used, lim)
	}
	if lim, _ := quotaOf(me, "series"); lim != 2 {
		t.Fatalf("series quota %d", lim)
	}
	// Ask: search, then request.
	var found []map[string]any
	expect(t, sam.do("GET", "/api/v1/requests/search?term=Saltmarsh", nil, &found), http.StatusOK)
	if len(found) == 0 || found[0]["title"] != "Saltmarsh" || found[0]["action"] != "ask" {
		t.Fatalf("search %v", found)
	}
	var created map[string]any
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010, "source": "phone"}, &created), http.StatusCreated)
	req := created["request"].(map[string]any)
	if req["status"] != "pending" || req["mine"] != true || !strings.Contains(req["next"].(string), "Waiting for H") {
		t.Fatalf("request %v", req)
	}
	expect(t, sam.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	if _, used := quotaOf(me, "film"); used != 1 {
		t.Fatalf("used %d after one request", used)
	}
	// Asking twice is refused; Mia's "Me too" uses none of her quota.
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010}, nil), http.StatusConflict)
	mia, _ := hw.member(t, "Mia", "member", "mia")
	expect(t, mia.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010}, &created), http.StatusCreated)
	if created["merged"] != true || len(created["request"].(map[string]any)["votes"].([]any)) != 1 {
		t.Fatalf("me too %v", created)
	}
	expect(t, mia.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	if _, used := quotaOf(me, "film"); used != 0 {
		t.Fatalf("a vote used quota: %d", used)
	}
	// The quota holds: two more films, then a 429 in plain words.
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812012}, nil), http.StatusCreated)
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812013}, nil), http.StatusCreated)
	resp := sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812003}, nil)
	expect(t, resp, http.StatusTooManyRequests)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "Monday 23 November") {
		t.Fatalf("quota problem %s", body)
	}
	// Admin APIs answer 403 to a member.
	for _, p := range []string{"/api/v1/indexers", "/api/v1/clients", "/api/v1/profiles", "/api/v1/qualities", "/api/v1/settings/general",
		"/api/v1/system/jobs", "/api/v1/system/schedules", "/api/v1/users", "/api/v1/users/options", "/api/v1/mediaservers",
		"/api/v1/notifications", "/api/v1/queue", "/api/v1/history", "/api/v1/films/lookup?term=x", "/api/v1/series/lookup?term=x",
		"/api/v1/migrate/latest", "/api/v1/tags", "/api/v1/settings/apikey", "/api/v1/system/health"} {
		if resp := sam.do("GET", p, nil, nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("GET %s as a member = %d, want 403", p, resp.StatusCode)
		}
	}
	reqID := int64(req["id"].(float64))
	for _, p := range [][2]string{{"POST", fmt.Sprintf("/api/v1/requests/%d/approve", reqID)}, {"POST", "/api/v1/films"},
		{"PATCH", fmt.Sprintf("/api/v1/users/%d", samID)}, {"POST", "/api/v1/mediaservers/plex/pin"}, {"POST", "/api/v1/notifications/test"}} {
		if resp := sam.do(p[0], p[1], map[string]any{}, nil); resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s as a member = %d, want 403", p[0], p[1], resp.StatusCode)
		}
	}
	// The compat APIs too (they could change the library).
	if resp := sam.do("GET", "/api/v3/movie", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("compat as a member = %d", resp.StatusCode)
	}
	// Sam may change his own notifications, nothing else.
	expect(t, sam.do("PATCH", "/api/v1/users/me", map[string]any{"role": "admin"}, nil), http.StatusForbidden)
	expect(t, sam.do("PATCH", "/api/v1/users/me", map[string]any{"notify": map[string]any{"approved": true, "available": true, "declined": true,
		"upgraded": false, "jellyfin": true, "plex": false, "email": false, "ntfy": false, "ntfyTopic": ""}}, &me), http.StatusOK)
	// The shell summary hides admin counts from members.
	var sum map[string]any
	expect(t, sam.do("GET", "/api/v1/system/summary", nil, &sum), http.StatusOK)
	// v0.3.3: a member's Requests count is what is ready for them, not what is
	// open: Sam's three requests are still on their way, so it says nothing.
	if c := sum["counts"].(map[string]any); c["indexersTotal"].(float64) != 0 || c["requests"].(float64) != 0 {
		t.Fatalf("member counts %v", c)
	}
}

// TestKidsSeeOnlyTitlesWithinTheLimit (checklist item 5).
func TestKidsSeeOnlyTitlesWithinTheLimit(t *testing.T) {
	hw := newHouseholdWorld(t)
	ids := map[string]int64{}
	for _, f := range []struct {
		name string
		tmdb int
	}{{"Little Thunder", 812011}, {"Saltmarsh", 812010}, {"Kite Season", 812013}} {
		var film map[string]any
		expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": f.tmdb, "monitored": true, "search": false}, &film), http.StatusCreated)
		ids[f.name] = int64(film["id"].(float64))
	}
	for _, s := range []struct {
		name string
		tmdb int
	}{{"Paper Boats", 91011}, {"Undertow", 91001}} {
		var sr map[string]any
		expect(t, hw.c.do("POST", "/api/v1/series", map[string]any{"tmdbId": s.tmdb, "monitored": true, "search": false}, &sr), http.StatusCreated)
		ids[s.name] = int64(sr["id"].(float64))
	}
	theo, theoID := hw.member(t, "Theo", "kids", "theo")
	// F7: kids get Discover and Requests by default; the owner opens the
	// library pages for Theo, and the certification limit still applies.
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", theoID), map[string]any{"pages": []string{"discover", "requests", "overview", "films", "series", "music", "forecast"}}, nil), http.StatusOK)
	var me map[string]any
	expect(t, theo.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	if me["role"] != "kids" || me["maxCertification"] != "PG" {
		t.Fatalf("theo %v", me)
	}
	titles := func(items []any, key string) []string {
		var out []string
		for _, it := range items {
			out = append(out, it.(map[string]any)[key].(string))
		}
		return out
	}
	var page map[string]any
	expect(t, theo.do("GET", "/api/v1/films", nil, &page), http.StatusOK)
	if got := strings.Join(titles(page["items"].([]any), "title"), ","); got != "Kite Season,Little Thunder" || page["total"].(float64) != 2 {
		t.Fatalf("theo's films: %s (total %v)", got, page["total"])
	}
	expect(t, hw.c.do("GET", "/api/v1/films", nil, &page), http.StatusOK)
	if page["total"].(float64) != 3 {
		t.Fatalf("owner sees %v films", page["total"])
	}
	expect(t, theo.do("GET", fmt.Sprintf("/api/v1/films/%d", ids["Saltmarsh"]), nil, nil), http.StatusNotFound)
	expect(t, theo.do("GET", fmt.Sprintf("/api/v1/films/%d", ids["Little Thunder"]), nil, nil), http.StatusOK)
	var series map[string]any
	expect(t, theo.do("GET", "/api/v1/series", nil, &series), http.StatusOK)
	if got := strings.Join(titles(series["items"].([]any), "title"), ","); got != "Paper Boats" {
		t.Fatalf("theo's series: %s", got)
	}
	expect(t, theo.do("GET", fmt.Sprintf("/api/v1/series/%d", ids["Undertow"]), nil, nil), http.StatusNotFound)
	expect(t, theo.do("GET", fmt.Sprintf("/api/v1/series/%d/episodes", ids["Undertow"]), nil, nil), http.StatusNotFound)
	// ⌘K, "Ask for something", the Overview and the Forecast filter too.
	var cmd map[string]any
	expect(t, theo.do("GET", "/api/v1/search?q=Salt", nil, &cmd), http.StatusOK)
	if len(cmd["library"].([]any)) != 0 || len(cmd["tmdb"].([]any)) != 0 {
		t.Fatalf("⌘K for kids %v", cmd)
	}
	var ask []map[string]any
	expect(t, theo.do("GET", "/api/v1/requests/search?term=Salt", nil, &ask), http.StatusOK)
	for _, a := range ask {
		if a["title"] == "Saltmarsh" || a["title"] == "Salt Flats Radio" || a["title"] == "Saltwater Kings" {
			t.Fatalf("kids search shows %v", a["title"])
		}
	}
	expect(t, theo.do("GET", "/api/v1/requests/search?term=Little", nil, &ask), http.StatusOK)
	if len(ask) == 0 || ask[0]["title"] != "Little Thunder" || ask[0]["action"] != "open" {
		t.Fatalf("kids search for Little %v", ask)
	}
	expect(t, theo.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010}, nil), http.StatusForbidden)
	// v0.3.0: the Overview is the owner's and admins'. Theo's Home is its own
	// answer, and it keeps to his limit too.
	expect(t, theo.do("GET", "/api/v1/overview", nil, nil), http.StatusForbidden)
	var home map[string]any
	expect(t, theo.do("GET", "/api/v1/home", nil, &home), http.StatusOK)
	if raw := fmt.Sprint(home); strings.Contains(raw, "Undertow") || strings.Contains(raw, "Saltmarsh") {
		t.Fatalf("Theo's Home shows a title above his limit: %v", home)
	}
	var fc map[string]any
	expect(t, theo.do("GET", "/api/v1/forecast", nil, &fc), http.StatusOK)
	for _, d := range fc["days"].([]any) {
		for _, it := range d.(map[string]any)["series"].([]any) {
			if it.(map[string]any)["title"] == "Undertow" {
				t.Fatal("Undertow on Theo's forecast")
			}
		}
	}
	var sum map[string]any
	expect(t, theo.do("GET", "/api/v1/system/summary", nil, &sum), http.StatusOK)
	if c := sum["counts"].(map[string]any); c["films"].(float64) != 2 || c["series"].(float64) != 1 {
		t.Fatalf("kids counts %v", c)
	}
	// Raising the limit to 15 shows Saltmarsh.
	var theoU map[string]any
	expect(t, hw.c.do("GET", "/api/v1/users/me", nil, nil), http.StatusOK)
	expect(t, theo.do("GET", "/api/v1/users/me", nil, &theoU), http.StatusOK)
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", int64(theoU["id"].(float64))), map[string]any{"maxCertification": "15"}, nil), http.StatusOK)
	expect(t, theo.do("GET", fmt.Sprintf("/api/v1/films/%d", ids["Saltmarsh"]), nil, nil), http.StatusOK)
}

// TestApprovingSaltmarshNotifiesSam (checklist item 6, with item 2's
// refresh after the real import): the owner approves Sam's request, a
// search is queued, the film is grabbed and imported, Jellyfin rescans
// only Saltmarsh's folder, and Sam is told by email and in his Jellyfin
// apps.
func TestApprovingSaltmarshNotifiesSam(t *testing.T) {
	hw := newHouseholdWorld(t)
	sam, _ := hw.member(t, "Sam", "member", "sam")
	var created map[string]any
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010}, &created), http.StatusCreated)
	id := int64(created["request"].(map[string]any)["id"].(float64))
	// The owner is told on Discord (request submitted).
	waitFor(t, "the request on Discord", 5*time.Second, func() bool { return len(hw.hooks.Posts("/api/webhooks/7/discord-secret")) > 0 })

	var list map[string]any
	expect(t, hw.c.do("GET", "/api/v1/requests?group=pending", nil, &list), http.StatusOK)
	if c := list["counts"].(map[string]any); c["pending"].(float64) != 1 {
		t.Fatalf("counts %v", c)
	}
	var v map[string]any
	expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/requests/%d/approve", id), map[string]any{"profileId": hw.profiles["Any"], "note": "Enjoy"}, &v), http.StatusOK)
	if v["status"] != "searching" || v["itemId"] == nil {
		t.Fatalf("approved %v", v)
	}
	filmID := int64(v["itemId"].(float64))
	// Approving queued the search: it grabs and imports.
	waitFor(t, "Saltmarsh to be imported", 30*time.Second, func() bool {
		var film map[string]any
		hw.c.do("GET", fmt.Sprintf("/api/v1/films/%d", filmID), nil, &film)
		return film["state"] == "ondisk"
	})
	waitFor(t, "the request to be available", 10*time.Second, func() bool {
		hw.c.do("GET", fmt.Sprintf("/api/v1/requests/%d", id), nil, &v)
		return v["status"] == "available"
	})
	// v0.3.3: Sam's Requests tab now says one is ready for him.
	var sum map[string]any
	expect(t, sam.do("GET", "/api/v1/system/summary", nil, &sum), http.StatusOK)
	if c := sum["counts"].(map[string]any); c["requests"].(float64) != 1 {
		t.Fatalf("Sam's ready count %v, want 1", c["requests"])
	}
	// Jellyfin rescans only Saltmarsh's folder (in its own view).
	waitFor(t, "the Jellyfin refresh", 10*time.Second, func() bool { return len(hw.jf.Updates()) > 0 })
	if got := hw.jf.Updates(); len(got) != 1 || got[0][0] != "/data/films/Saltmarsh (2026)" {
		t.Fatalf("jellyfin updates %v", got)
	}
	// Sam is told: approved, then available, by email and in Jellyfin.
	waitFor(t, "Sam's notifications", 10*time.Second, func() bool {
		n := 0
		for _, m := range hw.smtp.Mails() {
			if m.To[0] == "sam@home.lan" {
				n++
			}
		}
		return n >= 2 && len(hw.jf.Messages()) >= 4
	})
	var texts []string
	for _, m := range hw.jf.Messages() {
		texts = append(texts, m.Header)
	}
	if !strings.Contains(strings.Join(texts, "|"), "Saltmarsh is ready to watch") || !strings.Contains(strings.Join(texts, "|"), "Saltmarsh was approved") {
		t.Fatalf("jellyfin messages %v", texts)
	}
	for _, m := range hw.smtp.Mails() {
		if !m.TLS {
			t.Fatal("mail sent without STARTTLS")
		}
	}
	// Play hands off to Jellyfin once it's there.
	hw.jf.AddItem(testfakes.JellyfinItem{ID: "jf-saltmarsh", Name: "Saltmarsh", Type: "Movie", Year: 2026, TMDbID: 812010, Library: "Films"})
	var play map[string]any
	expect(t, sam.do("GET", fmt.Sprintf("/api/v1/play?kind=film&id=%d", filmID), nil, &play), http.StatusOK)
	links := play["links"].([]any)
	if len(links) != 1 || !strings.Contains(links[0].(map[string]any)["url"].(string), "jf-saltmarsh") {
		t.Fatalf("play %v", play)
	}
	// Secrets stayed out of the logs.
	for _, s := range []string{hw.jf.APIKey, "smtp-pass-0123", "discord-secret"} {
		if strings.Contains(hw.h.logs.String(), s) {
			t.Fatalf("secret %q in logs", s)
		}
	}
	// Decline and undo work too (on another request).
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812012}, &created), http.StatusCreated)
	id2 := int64(created["request"].(map[string]any)["id"].(float64))
	expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/requests/%d/decline", id2), map[string]any{"note": "Not this week"}, &v), http.StatusOK)
	if v["status"] != "declined" || !strings.Contains(v["next"].(string), "Not this week") {
		t.Fatalf("declined %v", v)
	}
	var me map[string]any
	expect(t, sam.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	if _, used := quotaOf(me, "film"); used != 1 {
		t.Fatalf("declined request still uses quota: %d", used)
	}
	expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/requests/%d/undo", id2), nil, &v), http.StatusOK)
	if v["status"] != "pending" {
		t.Fatalf("undo %v", v)
	}
}

func connectPlexViaAPI(t *testing.T, hw *householdWorld) map[string]any {
	t.Helper()
	var f map[string]any
	expect(t, hw.c.do("POST", "/api/v1/mediaservers/plex/pin", nil, &f), http.StatusCreated)
	if !strings.HasPrefix(f["authUrl"].(string), hw.plex.TV.URL+"/auth#?") {
		t.Fatalf("auth url %v", f["authUrl"])
	}
	flow := f["id"].(string)
	hw.plex.Approve(f["code"].(string), hw.plex.Account("harbour-h").Token)
	waitFor(t, "the PIN to be approved", 10*time.Second, func() bool {
		hw.c.do("GET", "/api/v1/mediaservers/plex/pin/"+url.PathEscape(flow), nil, &f)
		return f["done"] == true
	})
	servers := f["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("servers %v", servers)
	}
	conns := servers[0].(map[string]any)["connections"].([]any)
	if conns[0].(map[string]any)["local"] != true {
		t.Fatalf("connections not local first: %v", conns)
	}
	var srv map[string]any
	expect(t, hw.c.do("POST", "/api/v1/mediaservers/plex/connect", map[string]any{"flowId": flow, "machineId": hw.plex.MachineID}, &srv), http.StatusCreated)
	return srv
}

// TestPlexPinSignInAgainstTheFake (checklist item 1, the fake half): the
// owner links Plex with the PIN flow and three libraries are mapped; a
// household member then signs in with their Plex account; a stranger
// can't.
func TestPlexPinSignInAgainstTheFake(t *testing.T) {
	hw := newHouseholdWorld(t)
	srv := connectPlexViaAPI(t, hw)
	mapped := 0
	for _, l := range srv["libraries"].([]any) {
		if l.(map[string]any)["rootFolderId"] != nil {
			mapped++
		}
	}
	if mapped != 3 || srv["url"] != hw.plex.PMS.URL {
		t.Fatalf("plex %v", srv)
	}
	// Remap one library by hand, then back.
	key := srv["libraries"].([]any)[0].(map[string]any)["key"].(string)
	expect(t, hw.c.do("PUT", fmt.Sprintf("/api/v1/mediaservers/%d/libraries/%s", int64(srv["id"].(float64)), key), map[string]any{"rootFolderId": nil}, &srv), http.StatusOK)
	var methods map[string]any
	expect(t, hw.c.do("GET", "/api/v1/auth/methods", nil, &methods), http.StatusOK)
	if methods["plex"] != false {
		t.Fatalf("plex sign-in shown before household sign-in is on: %v", methods)
	}
	expect(t, hw.c.do("PUT", "/api/v1/mediaservers/settings", map[string]any{"playOpens": "plex", "householdSignIn": true}, nil), http.StatusOK)
	anon := hw.h.client()
	expect(t, anon.do("GET", "/api/v1/auth/methods", nil, &methods), http.StatusOK)
	if methods["plex"] != true || methods["jellyfin"] != true {
		t.Fatalf("methods %v", methods)
	}
	signIn := func(username string) *http.Response {
		var f map[string]any
		expect(t, anon.do("POST", "/api/v1/auth/plex/pin", nil, &f), http.StatusCreated)
		hw.plex.Approve(f["code"].(string), hw.plex.Account(username).Token)
		flow := f["id"].(string)
		waitFor(t, "approval", 10*time.Second, func() bool {
			anon.do("GET", "/api/v1/auth/plex/pin/"+flow, nil, &f)
			return f["done"] == true
		})
		if len(f["servers"].([]any)) != 0 {
			t.Fatal("servers listed to someone not signed in")
		}
		return anon.do("POST", "/api/v1/auth/plex/pin/"+flow+"/finish", nil, nil)
	}
	expect(t, signIn("stranger"), http.StatusForbidden)
	expect(t, signIn("sam-plex"), http.StatusOK)
	var me map[string]any
	expect(t, anon.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	if me["role"] != "member" || me["authSource"] != "plex" || len(me["links"].([]any)) != 1 {
		t.Fatalf("sam via plex %v", me)
	}
	// Jellyfin sign-in works the same way.
	jf := hw.h.client()
	expect(t, jf.do("POST", "/api/v1/auth/jellyfin", map[string]any{"username": "mia", "password": "wrong"}, nil), http.StatusUnauthorized)
	expect(t, jf.do("POST", "/api/v1/auth/jellyfin", map[string]any{"username": "mia", "password": "mia-jellyfin-pass"}, nil), http.StatusOK)
	expect(t, jf.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	if me["displayName"] != "mia" || me["authSource"] != "jellyfin" {
		t.Fatalf("mia via jellyfin %v", me)
	}
	// No token reached the log.
	for _, s := range []string{hw.plex.ServerToken, hw.plex.Account("harbour-h").Token, hw.plex.Account("sam-plex").Token} {
		if strings.Contains(hw.h.logs.String(), s) {
			t.Fatalf("plex token in logs")
		}
	}
}

// TestWatchlistBecomesRequests (checklist item 3): a title added to a
// linked user's Plex watchlist becomes a request on the next sync, within
// the user's quota and approval rules.
func TestWatchlistBecomesRequests(t *testing.T) {
	hw := newHouseholdWorld(t)
	connectPlexViaAPI(t, hw)
	sam, samID := hw.member(t, "Sam", "member", "")
	// Sam links his Plex account (PIN flow, his own approval).
	var f map[string]any
	expect(t, sam.do("POST", "/api/v1/users/me/plex/pin", nil, &f), http.StatusCreated)
	hw.plex.Approve(f["code"].(string), hw.plex.Account("sam-plex").Token)
	flow := f["id"].(string)
	waitFor(t, "approval", 10*time.Second, func() bool {
		sam.do("GET", "/api/v1/users/me/plex/pin/"+flow, nil, &f)
		return f["done"] == true
	})
	var me map[string]any
	expect(t, sam.do("POST", "/api/v1/users/me/plex/pin/"+flow, nil, &me), http.StatusOK)
	tok := hw.plex.Account("sam-plex").Token
	for _, it := range []testfakes.PlexItem{
		{RatingKey: "w1", Type: "movie", Title: "Saltmarsh", Year: 2026, TMDbID: 812010},
		{RatingKey: "w2", Type: "movie", Title: "Ferryman", Year: 2025, TMDbID: 812012, HideGuids: true},
		{RatingKey: "w3", Type: "movie", Title: "Kite Season", Year: 2026, TMDbID: 812013},
		{RatingKey: "w4", Type: "movie", Title: "Kestrel", Year: 2024, TMDbID: 812003},
	} {
		hw.plex.AddToWatchlist(tok, it)
	}
	j := runJob(t, hw.c, "request_sync")
	if !strings.Contains(j["message"].(string), "3 new requests") || !strings.Contains(j["message"].(string), "1 waiting for quota") {
		t.Fatalf("sync: %v", j["message"])
	}
	var list map[string]any
	expect(t, sam.do("GET", "/api/v1/requests", nil, &list), http.StatusOK)
	reqs := list["requests"].([]any)
	if len(reqs) != 3 {
		t.Fatalf("requests %v", reqs)
	}
	for _, r := range reqs {
		m := r.(map[string]any)
		if m["source"] != "watchlist" || m["status"] != "pending" {
			t.Fatalf("watchlist request %v", m)
		}
	}
	// A second sync changes nothing; raising the quota lets the fourth in.
	j = runJob(t, hw.c, "request_sync")
	if !strings.Contains(j["message"].(string), "0 new requests") {
		t.Fatalf("second sync %v", j["message"])
	}
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"quotas": []map[string]any{{"kind": "film", "limit": 5, "periodDays": 7}},
		"autoApprove": true}, nil), http.StatusOK)
	j = runJob(t, hw.c, "request_sync")
	if !strings.Contains(j["message"].(string), "1 new requests") {
		t.Fatalf("after raising the quota %v", j["message"])
	}
	// The watchlist is newest first, so Saltmarsh (added first) was the one
	// held back; with auto-approve on it was approved and searched at once.
	expect(t, sam.do("GET", "/api/v1/requests", nil, &list), http.StatusOK)
	var salt map[string]any
	for _, r := range list["requests"].([]any) {
		if r.(map[string]any)["title"] == "Saltmarsh" {
			salt = r.(map[string]any)
		}
	}
	if salt == nil || (salt["status"] != "searching" && salt["status"] != "available") || salt["itemId"] == nil {
		t.Fatalf("auto-approved %v", salt)
	}
	// The owner's own watchlist: added straight to the library.
	hw.plex.AddToWatchlist(hw.plex.Account("harbour-h").Token, testfakes.PlexItem{RatingKey: "w9", Type: "movie", Title: "Glass Harbour", Year: 2025, TMDbID: 812002})
	runJob(t, hw.c, "request_sync")
	var page map[string]any
	expect(t, hw.c.do("GET", "/api/v1/films?search=Glass", nil, &page), http.StatusOK)
	if page["total"].(float64) != 1 {
		t.Fatalf("owner's watchlist title not added: %v", page)
	}
}

// TestWatchlistWaitsForTMDB: a title synced while TMDB isn't set up (the
// first real-Plex check, before a TMDB key) or isn't answering is tried
// again on the next sync, not dropped for good.
func TestWatchlistWaitsForTMDB(t *testing.T) {
	hw := newHouseholdWorld(t)
	connectPlexViaAPI(t, hw)
	if err := hw.h.app.Secrets.Delete(context.Background(), app.TMDBKeyRef); err != nil {
		t.Fatal(err)
	}
	hw.plex.AddToWatchlist(hw.plex.Account("harbour-h").Token, testfakes.PlexItem{RatingKey: "w9", Type: "movie", Title: "Glass Harbour", Year: 2025, TMDbID: 812002})
	glass := func() float64 {
		var page map[string]any
		expect(t, hw.c.do("GET", "/api/v1/films?search=Glass", nil, &page), http.StatusOK)
		return page["total"].(float64)
	}
	for _, step := range []string{"no TMDB key", "still no key"} {
		j := runJob(t, hw.c, "request_sync")
		if msg := j["message"].(string); !strings.Contains(msg, "0 new requests") || !strings.Contains(msg, "1 to try again") {
			t.Fatalf("%s: %v", step, msg)
		}
		if glass() != 0 {
			t.Fatalf("%s: added without TMDB", step)
		}
	}
	var me map[string]any
	expect(t, hw.c.do("GET", "/api/v1/users/me", nil, &me), http.StatusOK)
	if note := me["links"].([]any)[0].(map[string]any)["lastSyncNote"].(string); !strings.Contains(note, "TMDB isn't set up") {
		t.Fatalf("link note doesn't say why: %q", note)
	}
	// The key is back but TMDB is down: still waiting.
	expect(t, hw.c.do("PUT", "/api/v1/settings/tmdb", map[string]string{"apiKey": tmdbKey}, nil), http.StatusOK)
	hw.tmdb.SetFailWith(http.StatusBadGateway)
	if j := runJob(t, hw.c, "request_sync"); !strings.Contains(j["message"].(string), "1 to try again") {
		t.Fatalf("TMDB down: %v", j["message"])
	}
	// TMDB answers: the title is added on the next sync.
	hw.tmdb.SetFailWith(0)
	if j := runJob(t, hw.c, "request_sync"); !strings.Contains(j["message"].(string), "1 new requests") || strings.Contains(j["message"].(string), "try again") {
		t.Fatalf("TMDB back: %v", j["message"])
	}
	if glass() != 1 {
		t.Fatal("owner's watchlist title not added once TMDB answered")
	}
}
