package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Discover (F2): rows from TMDB (the fake), each title marked with the
// household's state, asked for through the same request flow as Ask.

func rowIDs(idx map[string]any) []string {
	var out []string
	for _, r := range idx["rows"].([]any) {
		out = append(out, r.(map[string]any)["id"].(string))
	}
	return out
}

func rowByID(idx map[string]any, id string) map[string]any {
	for _, r := range idx["rows"].([]any) {
		if m := r.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

func itemsByTitle(page map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, it := range page["items"].([]any) {
		m := it.(map[string]any)
		out[m["title"].(string)] = m
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// TestDiscoverRowsStatesAndAsking: a member's Discover shows each title as
// in the library, on its way, asked for or free to ask for; asking from
// Discover is the ordinary request (quota, "Me too", approval), and the
// row says so afterwards.
func TestDiscoverRowsStatesAndAsking(t *testing.T) {
	hw := newHouseholdWorld(t)
	// The library: Glass Harbour on disk, Little Thunder followed (no file).
	var gh, lt map[string]any
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, &gh), http.StatusCreated)
	ghID := jsonNum(gh["id"].(float64))
	grab(t, hw.filmWorld, ghID, 2)
	waitFor(t, "Glass Harbour's import", 20*time.Second, func() bool {
		hw.c.do("GET", "/api/v1/films/"+ghID, nil, &gh)
		return gh["state"] == "ondisk"
	})
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812011, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, &lt), http.StatusCreated)
	sam, _ := hw.member(t, "Sam", "member", "sam")
	mia, _ := hw.member(t, "Mia", "member", "mia")
	expect(t, mia.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010, "source": "discover"}, nil), http.StatusCreated)

	var idx map[string]any
	expect(t, sam.do("GET", "/api/v1/discover", nil, &idx), http.StatusOK)
	ids := rowIDs(idx)
	for _, want := range []string{"trending-all", "because-film-812002", "popular-film", "popular-series", "cinemas", "coming-soon", "digital", "on-tv", "genre-film-35"} {
		if !contains(ids, want) {
			t.Fatalf("rows %v miss %s", ids, want)
		}
	}
	if ids[0] != "trending-all" {
		t.Fatalf("first row %s", ids[0])
	}
	because := rowByID(idx, "because-film-812002")
	if because["title"] != "Because you have Glass Harbour" || because["seed"].(map[string]any)["itemId"].(float64) <= 0 {
		t.Fatalf("seed row %v", because)
	}
	if g := rowByID(idx, "genre-film-35"); g["title"] != "Comedy films" || g["genre"].(float64) != 35 {
		t.Fatalf("genre row %v", g)
	}
	if n := len(idx["genres"].([]any)); n != 19+16 {
		t.Fatalf("%d genre chips", n)
	}
	var films map[string]any
	expect(t, sam.do("GET", "/api/v1/discover?kind=film", nil, &films), http.StatusOK)
	if fids := rowIDs(films); fids[0] != "trending-film" || contains(fids, "on-tv") || contains(fids, "popular-series") {
		t.Fatalf("film rows %v", fids)
	}
	expect(t, sam.do("GET", "/api/v1/discover?kind=music", nil, nil), http.StatusUnprocessableEntity)

	var row map[string]any
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-all", nil, &row), http.StatusOK)
	if row["title"] != "Trending this week" || len(row["items"].([]any)) != 20 || row["nextPage"].(float64) != 2 {
		t.Fatalf("trending: %v items, next %v", len(row["items"].([]any)), row["nextPage"])
	}
	items := itemsByTitle(row)
	check := func(title, state, action string) map[string]any {
		t.Helper()
		it, ok := items[title]
		if !ok {
			t.Fatalf("%s isn't in the row", title)
		}
		if it["state"] != state || it["action"] != action {
			t.Fatalf("%s: state %v action %v (note %q), want %s / %s", title, it["state"], it["action"], it["note"], state, action)
		}
		return it
	}
	ghItem := check("Glass Harbour", "available", "open")
	if ghItem["itemId"].(float64) <= 0 || !strings.HasPrefix(ghItem["backdropPath"].(string), "/b") || ghItem["rating"].(float64) <= 0 || ghItem["date"] == "" {
		t.Fatalf("Glass Harbour %v", ghItem)
	}
	check("Little Thunder", "coming", "open")
	salt := check("Saltmarsh", "requested", "metoo")
	if salt["request"].(map[string]any)["user"].(map[string]any)["name"] != "Mia" {
		t.Fatalf("Saltmarsh's request %v", salt["request"])
	}
	check("Northlight", "missing", "ask")
	if und := check("Undertow", "missing", "ask"); und["kind"] != "series" {
		t.Fatalf("Undertow %v", und)
	}
	var p2 map[string]any
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-all?page=2", nil, &p2), http.StatusOK)
	if n := len(p2["items"].([]any)); n != testfakes.Listed()-20 || p2["nextPage"].(float64) != 0 || p2["page"].(float64) != 2 {
		t.Fatalf("page 2: %d items, next %v", n, p2["nextPage"])
	}
	// Lists are cached: the same row again doesn't call TMDB.
	calls := hw.tmdb.CallCount()
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-all", nil, nil), http.StatusOK)
	if hw.tmdb.CallCount() != calls {
		t.Fatalf("a cached row called TMDB %d times", hw.tmdb.CallCount()-calls)
	}

	// Asking from Discover is an ordinary request.
	var created map[string]any
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812001, "source": "discover"}, &created), http.StatusCreated)
	reqID := int64(created["request"].(map[string]any)["id"].(float64))
	if created["request"].(map[string]any)["source"] != "discover" {
		t.Fatalf("source %v", created["request"])
	}
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010, "source": "discover"}, &created), http.StatusCreated)
	if created["merged"] != true {
		t.Fatalf("Me too from Discover %v", created)
	}
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-all", nil, &row), http.StatusOK)
	items = itemsByTitle(row)
	if n := check("Northlight", "requested", "asked"); n["request"].(map[string]any)["mine"] != true {
		t.Fatalf("Northlight %v", n)
	}
	check("Saltmarsh", "requested", "asked")
	// The quota holds (3 films a week; the vote used none).
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812003, "source": "discover"}, nil), http.StatusCreated)
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812005, "source": "discover"}, nil), http.StatusCreated)
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812006, "source": "discover"}, nil), http.StatusTooManyRequests)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "Quota used up") {
		t.Fatalf("quota problem %s", body)
	}

	// The detail panel.
	var d map[string]any
	expect(t, sam.do("GET", "/api/v1/discover/titles/film/812010", nil, &d), http.StatusOK)
	if d["title"] != "Saltmarsh" || d["runtime"].(float64) != 101 || d["certification"] != "15" || d["state"] != "requested" ||
		d["action"] != "asked" || d["cinema"] != "2026-03-01" || d["digital"] != "2026-10-20" || len(d["cast"].([]any)) != 6 ||
		!contains(toStrings(d["genres"]), "Mystery") || d["backdropPath"] != "/b812010.jpg" {
		t.Fatalf("Saltmarsh's detail %v", d)
	}
	if c := d["cast"].([]any)[0].(map[string]any); c["name"] == "" || c["character"] == "" || c["profilePath"] == "" {
		t.Fatalf("cast %v", c)
	}
	// A series: per-season choice, and the asked-for season shows.
	expect(t, sam.do("GET", "/api/v1/discover/titles/series/91001", nil, &d), http.StatusOK)
	seasons := d["seasons"].([]any)
	if d["title"] != "Undertow" || len(seasons) != 2 || d["network"] != "Harbour One" || d["runtime"].(float64) != 52 {
		t.Fatalf("Undertow's detail %v", d)
	}
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "series", "tmdbId": 91001, "seasons": []int{2}, "source": "discover"}, nil), http.StatusCreated)
	expect(t, sam.do("GET", "/api/v1/discover/titles/series/91001", nil, &d), http.StatusOK)
	seasons = d["seasons"].([]any)
	s1, s2 := seasons[0].(map[string]any), seasons[1].(map[string]any)
	if s1["requested"] != false || s2["requested"] != true || s2["episodes"].(float64) != 8 || d["state"] != "requested" {
		t.Fatalf("seasons after asking for season 2: %v / %v (%v)", s1, s2, d["state"])
	}
	// "More like this" and the rows that don't exist.
	expect(t, sam.do("GET", "/api/v1/discover/rows/like-film-812011", nil, &row), http.StatusOK)
	if row["title"] != "More like this" || len(row["items"].([]any)) == 0 {
		t.Fatalf("more like this %v", row)
	}
	for _, it := range row["items"].([]any) {
		if it.(map[string]any)["tmdbId"].(float64) == 812011 {
			t.Fatal("a title is like itself")
		}
	}
	for _, bad := range []string{"nope", "because-film-812001", "genre-film-999999", "like-person-1", "because-film-x"} {
		expect(t, sam.do("GET", "/api/v1/discover/rows/"+bad, nil, nil), http.StatusNotFound)
	}
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-all?page=501", nil, nil), http.StatusUnprocessableEntity)
	expect(t, sam.do("GET", "/api/v1/discover/titles/film/1", nil, nil), http.StatusNotFound)
	expect(t, sam.do("GET", "/api/v1/discover/titles/music/1", nil, nil), http.StatusNotFound)

	// The owner approves Sam's Northlight: the row follows along.
	expect(t, hw.c.do("POST", fmt.Sprintf("/api/v1/requests/%d/approve", reqID), map[string]any{}, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-all", nil, &row), http.StatusOK)
	items = itemsByTitle(row)
	n := items["Northlight"]
	if n["action"] != "asked" || n["itemId"].(float64) <= 0 {
		t.Fatalf("Northlight after approval %v", n)
	}
	if st := n["request"].(map[string]any)["status"]; st != "approved" && st != "searching" {
		t.Fatalf("Northlight's request is %v", st)
	}
	// Signed out: nothing.
	expect(t, hw.h.client().do("GET", "/api/v1/discover", nil, nil), http.StatusUnauthorized)
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

// TestDiscoverForKids: a kids account sees only titles within its limit
// in every row, the detail and the "Because you have …" seeds, and its
// genre rows are the family ones.
func TestDiscoverForKids(t *testing.T) {
	hw := newHouseholdWorld(t)
	for _, id := range []int{812011, 812010} { // Little Thunder (U), then Saltmarsh (15), newest
		expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": id, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, nil), http.StatusCreated)
		time.Sleep(5 * time.Millisecond)
	}
	var owner map[string]any
	expect(t, hw.c.do("GET", "/api/v1/discover", nil, &owner), http.StatusOK)
	if !contains(rowIDs(owner), "because-film-812010") {
		t.Fatalf("owner's rows %v", rowIDs(owner))
	}
	theo, _ := hw.member(t, "Theo", "kids", "theo")
	var idx map[string]any
	expect(t, theo.do("GET", "/api/v1/discover", nil, &idx), http.StatusOK)
	ids := rowIDs(idx)
	if contains(ids, "because-film-812010") || !contains(ids, "because-film-812011") {
		t.Fatalf("kids' seeds %v", ids)
	}
	for _, want := range []string{"genre-film-10751", "genre-film-16", "genre-series-10762"} {
		if !contains(ids, want) {
			t.Fatalf("kids' rows %v miss %s", ids, want)
		}
	}
	allowed := map[string]bool{"Little Thunder": true, "Kite Season": true, "Paper Boats": true}
	for _, id := range ids {
		var row map[string]any
		expect(t, theo.do("GET", "/api/v1/discover/rows/"+id, nil, &row), http.StatusOK)
		for title := range itemsByTitle(row) {
			if !allowed[title] {
				t.Fatalf("row %s shows Theo %s", id, title)
			}
		}
	}
	var row map[string]any
	expect(t, theo.do("GET", "/api/v1/discover/rows/trending-all", nil, &row), http.StatusOK)
	items := itemsByTitle(row)
	if len(items) != 3 || row["nextPage"].(float64) != 0 {
		t.Fatalf("Theo's trending %v (next %v)", items, row["nextPage"])
	}
	if items["Little Thunder"]["state"] != "coming" || items["Kite Season"]["action"] != "ask" {
		t.Fatalf("Theo's states %v", items)
	}
	expect(t, theo.do("GET", "/api/v1/discover/rows/because-film-812010", nil, nil), http.StatusNotFound)
	expect(t, theo.do("GET", "/api/v1/discover/titles/film/812010", nil, nil), http.StatusNotFound)
	expect(t, theo.do("GET", "/api/v1/discover/titles/series/91001", nil, nil), http.StatusNotFound)
	var d map[string]any
	expect(t, theo.do("GET", "/api/v1/discover/titles/film/812013", nil, &d), http.StatusOK)
	if d["title"] != "Kite Season" || d["certification"] != "PG" {
		t.Fatalf("Kite Season %v", d)
	}
	// Asking: within the limit works, above it is refused.
	expect(t, theo.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812013, "source": "discover"}, nil), http.StatusCreated)
	expect(t, theo.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010, "source": "discover"}, nil), http.StatusForbidden)
	expect(t, theo.do("GET", "/api/v1/discover/rows/trending-all", nil, &row), http.StatusOK)
	if ks := itemsByTitle(row)["Kite Season"]; ks["state"] != "requested" || ks["action"] != "asked" {
		t.Fatalf("Kite Season after asking %v", ks)
	}
}

// TestDiscoverWhenTMDBIsDown: rows already fetched keep showing from the
// cache; a row TMDB can't answer is a plain-words problem with a next
// step; with no key, members are told to ask the owner.
func TestDiscoverWhenTMDBIsDown(t *testing.T) {
	hw := newHouseholdWorld(t)
	sam, _ := hw.member(t, "Sam", "member", "sam")
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-all", nil, nil), http.StatusOK)
	hw.tmdb.SetFailWith(http.StatusUnauthorized)
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-all", nil, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/discover/rows/popular-series", nil, nil), http.StatusBadGateway)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "TMDB didn't answer") || !strings.Contains(body, "Try again") {
		t.Fatalf("outage problem %s", body)
	}
	hw.tmdb.SetFailWith(0)
	if err := hw.h.app.Secrets.Delete(context.Background(), app.TMDBKeyRef); err != nil {
		t.Fatal(err)
	}
	expect(t, sam.do("GET", "/api/v1/discover", nil, nil), http.StatusUnprocessableEntity)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "Ask the owner") {
		t.Fatalf("no-key problem for a member %s", body)
	}
	expect(t, hw.c.do("GET", "/api/v1/discover/rows/trending-all", nil, nil), http.StatusUnprocessableEntity)
	if body, _ := lastBody.Load().(string); !strings.Contains(body, "Settings · General · Metadata") {
		t.Fatalf("no-key problem for the owner %s", body)
	}
}
