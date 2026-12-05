package app_test

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
)

// Home for the household, the library as rows and Discover's studios
// (field notes F25, v0.3.0).

func cardTitles(list any) []string {
	out := []string{}
	for _, c := range list.([]any) {
		out = append(out, c.(map[string]any)["title"].(string))
	}
	return out
}

func cardByTitle(list any, title string) map[string]any {
	for _, c := range list.([]any) {
		if m := c.(map[string]any); m["title"] == title {
			return m
		}
	}
	return nil
}

// TestHouseholdHome (F25 decision 4): everyone lands on Home, and a
// member's is their own. The answer holds Ready for you, their own
// requests and (with a library page) what is new, and nothing an admin
// sees: no Needs you, no board, no instruments, nobody else's requests.
// A kids account's Home shows no title above its limit. The owner's
// Overview is closed to members.
func TestHouseholdHome(t *testing.T) {
	hw := newHouseholdWorld(t)
	// The library: Glass Harbour (12A) and Little Thunder (PG) on disk.
	var gh, lt map[string]any
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, &gh), http.StatusCreated)
	ghID := jsonNum(gh["id"].(float64))
	grab(t, hw.filmWorld, ghID, 2)
	waitFor(t, "Glass Harbour's import", 20*time.Second, func() bool {
		hw.c.do("GET", "/api/v1/films/"+ghID, nil, &gh)
		return gh["state"] == "ondisk"
	})
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812011, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, &lt), http.StatusCreated)
	ltID := jsonNum(lt["id"].(float64))
	grab(t, hw.filmWorld, ltID, 1)
	waitFor(t, "Little Thunder's import", 20*time.Second, func() bool {
		hw.c.do("GET", "/api/v1/films/"+ltID, nil, &lt)
		return lt["state"] == "ondisk"
	})

	sam, samID := hw.member(t, "Sam", "member", "sam")
	mia, _ := hw.member(t, "Mia", "member", "mia")
	theo, _ := hw.member(t, "Theo", "kids", "theo")
	// A new account has Home among its pages and lands on it.
	var me map[string]any
	expect(t, sam.do("GET", "/api/v1/auth/me", nil, &me), http.StatusOK)
	if me["landingPage"] != "overview" || !strings.Contains(fmt.Sprint(me["pages"]), "overview") {
		t.Fatalf("Sam: pages %v, landing %v", me["pages"], me["landingPage"])
	}
	// Sam asks for Saltmarsh; Mia asks for Halcyon Road.
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010, "source": "discover"}, nil), http.StatusCreated)
	expect(t, mia.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812004, "source": "discover"}, nil), http.StatusCreated)

	var home map[string]any
	expect(t, sam.do("GET", "/api/v1/home", nil, &home), http.StatusOK)
	// Only these keys, ever: nothing of the owner's Overview can ride along.
	keys := []string{}
	for k := range home {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// v0.3.3: flights are Sam's own requests again, as the harbour's cards.
	if got := strings.Join(keys, ","); got != "flights,hero,ready,recent,requests" {
		t.Errorf("Sam's Home has keys %s, want flights, hero, ready, recent and requests only", got)
	}
	for _, f := range home["flights"].([]any) {
		fl := f.(map[string]any)
		for _, owners := range []string{"client", "indexer", "score", "release", "queueId", "forName"} {
			if _, ok := fl[owners]; ok {
				t.Errorf("Sam's flight carries the owner's %q: %v", owners, fl)
			}
		}
	}
	for _, admin := range []string{"needs", "board", "pressure", "downloading", "wanted", "warnings", "landed"} {
		if _, ok := home[admin]; ok {
			t.Errorf("Sam's Home carries the admin's %q", admin)
		}
	}
	ready := cardTitles(home["ready"])
	if !contains(ready, "Glass Harbour") || !contains(ready, "Little Thunder") {
		t.Errorf("Sam's Ready for you = %v", ready)
	}
	if c := cardByTitle(home["ready"], "Glass Harbour"); c["tone"] != "ok" || c["badge"] != "" || c["atWord"] != "docked" || c["playable"] != true ||
		c["href"] != "/title/film/812002" {
		t.Errorf("Glass Harbour's card = %v", c)
	}
	if hero, _ := home["hero"].(map[string]any); hero == nil || hero["backdropPath"] == "" || hero["reason"] != "new" {
		t.Errorf("Sam's hero = %v", home["hero"])
	}
	reqs := cardTitles(home["requests"])
	if len(reqs) != 1 || reqs[0] != "Saltmarsh" {
		t.Errorf("Sam's requests = %v, want only his own (Saltmarsh), never Mia's", reqs)
	}
	if c := cardByTitle(home["requests"], "Saltmarsh"); c["badge"] != "Asked" || c["tone"] != "idle" {
		t.Errorf("Saltmarsh's card = %v", c)
	}
	if len(home["recent"].([]any)) != 0 {
		t.Errorf("without a library page there is no New in the library: %v", home["recent"])
	}
	// The owner's Overview and its week are closed to the household.
	for _, path := range []string{"/api/v1/overview", "/api/v1/overview/week"} {
		var prob map[string]any
		expect(t, sam.do("GET", path, nil, &prob), http.StatusForbidden)
		if prob["fix"] == "" || prob["detail"] == "" {
			t.Errorf("%s: problem %v", path, prob)
		}
	}

	// With the Films page, a card opens the library, and what is ready stays out of "New".
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": []string{"discover", "requests", "overview", "films"}}, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/home", nil, &home), http.StatusOK)
	if c := cardByTitle(home["ready"], "Glass Harbour"); c["href"] != "/title/film/812002" {
		t.Errorf("with Films, Glass Harbour opens %v", c["href"])
	}
	for _, c := range cardTitles(home["recent"]) {
		if contains(cardTitles(home["ready"]), c) {
			t.Errorf("%s is in Ready for you and in New in the library", c)
		}
	}

	// Once approved and on disk, Sam's own request is ready for him, first.
	var list struct {
		Requests []map[string]any
	}
	expect(t, hw.c.do("GET", "/api/v1/requests", nil, &list), http.StatusOK)
	for _, r := range list.Requests {
		if r["title"] == "Saltmarsh" {
			expect(t, hw.c.do("POST", "/api/v1/requests/"+jsonNum(r["id"].(float64))+"/approve", map[string]any{"profileId": hw.profiles["Any"]}, nil), http.StatusOK)
		}
	}
	waitFor(t, "Saltmarsh to arrive for Sam", 30*time.Second, func() bool {
		expect(t, sam.do("GET", "/api/v1/home", nil, &home), http.StatusOK)
		// The card from Sam's arrived request ("You asked"), not the library's
		// card for the same film: that one docks a moment before the request
		// is marked arrived, and the checks below need the request's (item 142's
		// kind of race; before 107 the request's card alone said "Ready").
		c := cardByTitle(home["ready"], "Saltmarsh")
		return c != nil && c["atWord"] == "docked" && c["meta"] == "You asked"
	})
	if first := cardTitles(home["ready"])[0]; first != "Saltmarsh" {
		t.Errorf("Ready for you starts with %s, want Sam's own Saltmarsh", first)
	}
	if hero, _ := home["hero"].(map[string]any); hero == nil || hero["title"] != "Saltmarsh" || hero["reason"] != "yours" {
		t.Errorf("Sam's hero = %v", home["hero"])
	}
	if len(home["requests"].([]any)) != 0 {
		t.Errorf("an arrived request is ready, not on its way: %v", home["requests"])
	}

	// Theo (kids, PG): nothing above his limit, anywhere in the answer.
	var kid map[string]any
	expect(t, theo.do("GET", "/api/v1/home", nil, &kid), http.StatusOK)
	raw := fmt.Sprint(kid)
	for _, above := range []string{"Glass Harbour", "Saltmarsh", "Halcyon Road"} {
		if strings.Contains(raw, above) {
			t.Errorf("Theo's Home shows %s, which is above his limit", above)
		}
	}
	if got := cardTitles(kid["ready"]); len(got) != 1 || got[0] != "Little Thunder" {
		t.Errorf("Theo's Ready for you = %v, want Little Thunder only", got)
	}
	if hero, _ := kid["hero"].(map[string]any); hero != nil && hero["title"] != "Little Thunder" {
		t.Errorf("Theo's hero = %v", hero)
	}
	if len(kid["requests"].([]any)) != 0 {
		t.Errorf("Theo's requests = %v", kid["requests"])
	}

	// The owner can load it too ("View as the household").
	expect(t, hw.c.do("GET", "/api/v1/home", nil, nil), http.StatusOK)
	// Without Home among their pages, it is closed.
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": []string{"discover", "requests"}}, nil), http.StatusOK)
	var prob map[string]any
	expect(t, sam.do("GET", "/api/v1/home", nil, &prob), http.StatusForbidden)
	if d, _ := prob["detail"].(string); !strings.Contains(d, "can't open Home") {
		t.Errorf("403 problem = %v", prob)
	}
}

// TestLibraryRows: Films as rows (v0.3.0). The rows that have something in
// them come back in order, capped at 20, in the harbour's words, with the
// counts for the page's sentence; a kids account sees only its titles; the
// page's access rule holds.
func TestLibraryRows(t *testing.T) {
	hw := newHouseholdWorld(t)
	var gh map[string]any
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, &gh), http.StatusCreated)
	ghID := jsonNum(gh["id"].(float64))
	grab(t, hw.filmWorld, ghID, 2)
	waitFor(t, "Glass Harbour's import", 20*time.Second, func() bool {
		hw.c.do("GET", "/api/v1/films/"+ghID, nil, &gh)
		return gh["state"] == "ondisk"
	})
	// Wanted: Saltmarsh and Little Thunder (PG), released and not here.
	for _, id := range []int{812010, 812011} {
		expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": id, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, nil), http.StatusCreated)
	}
	var rows map[string]any
	expect(t, hw.c.do("GET", "/api/v1/library/rows?kind=film", nil, &rows), http.StatusOK)
	counts := rows["counts"].(map[string]any)
	if counts["total"] != float64(3) || counts["wanted"] != float64(2) || counts["atSea"] != float64(0) {
		t.Errorf("counts = %v", counts)
	}
	byID := map[string]map[string]any{}
	var order []string
	for _, r := range rows["rows"].([]any) {
		m := r.(map[string]any)
		byID[m["id"].(string)] = m
		order = append(order, m["id"].(string))
		if n := len(m["items"].([]any)); n == 0 || n > 20 {
			t.Errorf("row %s has %d cards", m["id"], n)
		}
	}
	if len(order) < 2 || order[0] != "docked" || order[1] != "sea" {
		t.Fatalf("rows = %v, want docked then sea first", order)
	}
	if c := cardByTitle(byID["docked"]["items"], "Glass Harbour"); c == nil || c["badge"] != "" || c["tone"] != "ok" ||
		c["atWord"] != "docked" || c["at"].(float64) <= 0 || c["href"] != "/title/film/812002" || c["playable"] != true {
		t.Errorf("docked card = %v", c)
	}
	sea := byID["sea"]
	if c := cardByTitle(sea["items"], "Saltmarsh"); c == nil || c["badge"] != "Wanted" || c["tone"] != "warn" || c["atWord"] != "searched" {
		t.Errorf("wanted card = %v", c)
	}
	if sea["note"] != "2 wanted" || sea["more"] != "/films?state=wanted" || sea["shape"] != "poster" {
		t.Errorf("sea row = %v %v %v", sea["note"], sea["more"], sea["shape"])
	}

	// Theo needs the Films page; with it he sees only what is within his limit.
	theo, theoID := hw.member(t, "Theo", "kids", "theo")
	expect(t, theo.do("GET", "/api/v1/library/rows?kind=film", nil, nil), http.StatusForbidden)
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", theoID), map[string]any{"pages": []string{"discover", "requests", "overview", "films"}}, nil), http.StatusOK)
	var kid map[string]any
	expect(t, theo.do("GET", "/api/v1/library/rows?kind=film", nil, &kid), http.StatusOK)
	if raw := fmt.Sprint(kid); strings.Contains(raw, "Glass Harbour") || strings.Contains(raw, "Saltmarsh") || !strings.Contains(raw, "Little Thunder") {
		t.Errorf("Theo's rows = %v", kid)
	}
	if kid["counts"].(map[string]any)["total"] != float64(1) {
		t.Errorf("Theo's counts = %v", kid["counts"])
	}
	// Series and music answer too (empty libraries: no rows).
	for _, kind := range []string{"series", "music"} {
		var r map[string]any
		expect(t, hw.c.do("GET", "/api/v1/library/rows?kind="+kind, nil, &r), http.StatusOK)
		if r["kind"] != kind || len(r["rows"].([]any)) != 0 {
			t.Errorf("%s rows = %v", kind, r)
		}
	}
}

// TestLibraryRowsNeverEmpty: a library with a title and nothing new,
// wanted or moving still gets a row (the newest), so the Rows view never
// says "no films" over a library that has some.
func TestLibraryRowsNeverEmpty(t *testing.T) {
	hw := newHouseholdWorld(t)
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "profileId": hw.profiles["Any"], "monitored": false, "search": false}, nil), http.StatusCreated)
	var rows map[string]any
	expect(t, hw.c.do("GET", "/api/v1/library/rows?kind=film", nil, &rows), http.StatusOK)
	list := rows["rows"].([]any)
	if len(list) != 1 {
		t.Fatalf("rows = %v, want the one fallback row", rows["rows"])
	}
	row := list[0].(map[string]any)
	if row["id"] != "all" || row["title"] != "In the library" || row["more"] != "/films?sort=title" {
		t.Errorf("row = %v %v %v", row["id"], row["title"], row["more"])
	}
	if c := cardByTitle(row["items"], "Glass Harbour"); c == nil || c["badge"] != "Not followed" {
		t.Errorf("card = %v", c)
	}
}

// TestDiscoverStudios: the library's studios and networks, as tiles on
// Discover, each opening that studio's titles from TMDB. The id comes from
// the cached title details, so a second look makes no TMDB call.
func TestDiscoverStudios(t *testing.T) {
	hw := newHouseholdWorld(t)
	for _, id := range []int{812002, 812010, 812011} {
		expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": id, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, nil), http.StatusCreated)
	}
	var idx map[string]any
	expect(t, hw.c.do("GET", "/api/v1/discover?kind=film", nil, &idx), http.StatusOK)
	studios := idx["studios"].([]any)
	if len(studios) != 1 {
		t.Fatalf("studios = %v", studios)
	}
	st := studios[0].(map[string]any)
	if st["name"] != "Harbour Pictures" || st["kind"] != "film" || st["here"] != float64(3) || st["row"] != "studio-film-9001" {
		t.Fatalf("studio = %v", st)
	}
	var row map[string]any
	expect(t, hw.c.do("GET", "/api/v1/discover/rows/studio-film-9001", nil, &row), http.StatusOK)
	if row["title"] != "Harbour Pictures" || len(row["items"].([]any)) == 0 {
		t.Errorf("studio row = %v", row["title"])
	}
	// A studio row for series, or a network row for films, isn't a row.
	expect(t, hw.c.do("GET", "/api/v1/discover/rows/studio-series-9001", nil, nil), http.StatusNotFound)
	expect(t, hw.c.do("GET", "/api/v1/discover/rows/network-film-9001", nil, nil), http.StatusNotFound)

	// A kids account: only its titles count, and the studio's grid is filtered.
	theo, _ := hw.member(t, "Theo", "kids", "theo")
	var kid map[string]any
	expect(t, theo.do("GET", "/api/v1/discover?kind=film", nil, &kid), http.StatusOK)
	ks := kid["studios"].([]any)
	if len(ks) != 1 || ks[0].(map[string]any)["here"] != float64(1) {
		t.Fatalf("Theo's studios = %v", ks)
	}
	expect(t, theo.do("GET", "/api/v1/discover/rows/studio-film-9001", nil, &row), http.StatusOK)
	for title := range itemsByTitle(row) {
		if title != "Little Thunder" && title != "Kite Season" {
			t.Errorf("Theo's studio grid shows %s", title)
		}
	}
}
