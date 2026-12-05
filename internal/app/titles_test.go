package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// v0.3.2 (field notes F24, F25 phase 2, item 56): one page per title, a
// person's page, a collection's list, the Films page's Collections row and
// "Add with…". Everything runs on the fakes.

func people(title map[string]any) []map[string]any {
	var out []map[string]any
	for _, p := range title["people"].([]any) {
		out = append(out, p.(map[string]any))
	}
	return out
}

func titlesOf(page map[string]any) []string {
	var out []string
	for _, it := range page["titles"].([]any) {
		out = append(out, it.(map[string]any)["title"].(string))
	}
	return out
}

func addFilm(t *testing.T, hw *householdWorld, tmdbID int) string {
	t.Helper()
	var f map[string]any
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": tmdbID, "profileId": hw.profiles["Any"], "monitored": true, "search": false}, &f), http.StatusCreated)
	return jsonNum(f["id"].(float64))
}

// TestTitlePage: the same answer for a title the library has and one it
// doesn't; the director first, then the cast, then the writers; the
// trailer as a link out; logo art only when it reads on a dark ground; the
// film's collection with what the library has of it.
func TestTitlePage(t *testing.T) {
	hw := newHouseholdWorld(t)
	addFilm(t, hw, 812001) // Northlight: The Northern Coast, 1 of 3
	addFilm(t, hw, 812002) // Glass Harbour: the pale logo
	addFilm(t, hw, 812003) // Kestrel: the dark logo

	var north map[string]any
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812001", nil, &north), http.StatusOK)
	if north["title"] != "Northlight" || north["tagline"] != "The last light on the northern coast." || north["library"] != true ||
		north["originalLanguage"] != "English" || north["imdbId"] != "tt9120010" || north["physical"] == "" {
		t.Fatalf("Northlight: %v", north)
	}
	ps := people(north)
	if len(ps) < 8 || ps[0]["name"] != "Morgan Quill" || ps[0]["role"] != "Director" || ps[0]["crew"] != true {
		t.Fatalf("the director isn't first: %v", ps)
	}
	if ps[1]["name"] != "Ada Marsh" || ps[1]["role"] != "Keeper" || ps[1]["crew"] != false || int(ps[1]["id"].(float64)) != testfakes.CastID {
		t.Fatalf("the cast doesn't follow the director: %v", ps[1])
	}
	if last := ps[len(ps)-1]; last["name"] != "Corin Vale" || last["role"] != "Writer" {
		t.Fatalf("the writer isn't last: %v", last)
	}
	for _, p := range ps {
		if p["name"] == "Petra Lund" {
			t.Fatalf("a director of photography is on the page: %v", ps)
		}
	}
	// 812001 has a trailer (the featurette before it isn't one); a link out only.
	if got := north["trailerUrl"]; got != "https://www.youtube.com/watch?v=trl00812001" {
		t.Fatalf("trailer = %v", got)
	}
	col := north["collection"].(map[string]any)
	if col["name"] != "The Northern Coast" || col["here"].(float64) != 2 || col["total"].(float64) != 3 {
		t.Fatalf("collection = %v", col)
	}
	if north["logoPath"] != "" {
		t.Fatalf("Northlight has no logo art, got %v", north["logoPath"])
	}

	// Logo art: the pale one is used, the dark one keeps the text title.
	var glass, kestrel map[string]any
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812002", nil, &glass), http.StatusOK)
	if glass["logoPath"] != testfakes.LightLogo {
		t.Fatalf("Glass Harbour's pale logo isn't used: %v", glass["logoPath"])
	}
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812003", nil, &kestrel), http.StatusOK)
	if kestrel["logoPath"] != "" {
		t.Fatalf("Kestrel's dark logo is used: %v", kestrel["logoPath"])
	}

	// A title that isn't here: the same shape, and every fifth has no trailer.
	var kite map[string]any
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812010", nil, &kite), http.StatusOK)
	if kite["title"] != "Saltmarsh" || kite["library"] != false || kite["state"] != "missing" || kite["action"] != "ask" ||
		kite["trailerUrl"] != "" || kite["collection"] != nil || kite["copy"] != nil || len(people(kite)) < 8 {
		t.Fatalf("Saltmarsh: %v", kite)
	}

	// A series: its creator first; specials apart from the seasons.
	var long map[string]any
	expect(t, hw.c.do("GET", fmt.Sprintf("/api/v1/titles/series/%d", testfakes.LongShowID), nil, &long), http.StatusOK)
	if ps := people(long); ps[0]["name"] != "Wyn Carrow" || ps[0]["role"] != "Creator" {
		t.Fatalf("the creator isn't first: %v", ps[0])
	}
	if n := len(long["seasons"].([]any)); n != 15 {
		t.Fatalf("%d seasons, want 15 (specials apart)", n)
	}
	if sp := long["specials"].(map[string]any); sp["name"] != "Specials" || sp["episodes"].(float64) != 3 {
		t.Fatalf("specials = %v", sp)
	}
	if long["lastAired"] != "2026-11-20" {
		t.Fatalf("last aired = %v", long["lastAired"])
	}

	// TMDB can't be reached: a library title still has its page, from the
	// library's own facts; a title that isn't here says so plainly.
	hw.h.app.DB.SQL.Exec("DELETE FROM metadata_cache") //nolint:errcheck // a cold cache for this check
	hw.tmdb.SetFailWith(http.StatusBadGateway)
	var offline map[string]any
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812001", nil, &offline), http.StatusOK)
	if offline["title"] != "Northlight" || offline["tagline"] != "The last light on the northern coast." || offline["state"] != "coming" ||
		offline["collection"].(map[string]any)["here"].(float64) != 2 || len(offline["genres"].([]any)) == 0 {
		t.Fatalf("offline Northlight: %v", offline)
	}
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812010", nil, nil), http.StatusBadGateway)
	hw.tmdb.SetFailWith(0)
}

// TestTitlePageAccess: Discover opens any title; without it, only titles
// the library has, with that library page. A kids account gets "not here"
// above its limit, on the title, the person and the collection.
func TestTitlePageAccess(t *testing.T) {
	hw := newHouseholdWorld(t)
	addFilm(t, hw, 812002) // Glass Harbour, 12A
	addFilm(t, hw, 812011) // Little Thunder, U
	addFilm(t, hw, 812001) // Northlight, 12A (The Northern Coast with Glass Harbour)

	// Mia: Films only.
	mia, miaID := hw.member(t, "Mia", "member", "")
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", miaID), map[string]any{"pages": []string{"films"}, "landingPage": "films"}, nil), http.StatusOK)
	var title map[string]any
	expect(t, mia.do("GET", "/api/v1/titles/film/812002", nil, &title), http.StatusOK)
	if title["library"] != true || title["studioId"].(float64) != 0 {
		t.Fatalf("Mia's Glass Harbour: library %v studio %v", title["library"], title["studioId"])
	}
	expect(t, mia.do("GET", "/api/v1/titles/film/812010", nil, nil), http.StatusForbidden)
	expect(t, mia.do("GET", "/api/v1/titles/series/91001", nil, nil), http.StatusForbidden)
	// A person's page for her: only what the library has.
	var person map[string]any
	expect(t, mia.do("GET", fmt.Sprintf("/api/v1/people/%d", testfakes.CastID), nil, &person), http.StatusOK)
	if got := titlesOf(person); len(got) != 3 || person["here"].(float64) != 3 {
		t.Fatalf("Mia sees %v of Ada Marsh's titles", got)
	}
	var col map[string]any
	expect(t, mia.do("GET", "/api/v1/collections/5001", nil, &col), http.StatusOK)
	if got := titlesOf(col); len(got) != 2 || col["here"].(float64) != 2 {
		t.Fatalf("Mia's collection: %v", got)
	}

	// Sam: Discover, no Films. The title opens; its library detail doesn't.
	sam, _ := hw.member(t, "Sam", "member", "")
	expect(t, sam.do("GET", "/api/v1/titles/film/812002", nil, &title), http.StatusOK)
	if title["library"] != false || title["copy"] != nil || title["studioId"].(float64) != testfakes.StudioID {
		t.Fatalf("Sam's Glass Harbour: library %v copy %v studio %v", title["library"], title["copy"], title["studioId"])
	}
	expect(t, sam.do("GET", fmt.Sprintf("/api/v1/people/%d", testfakes.DirectorID), nil, &person), http.StatusOK)
	got := titlesOf(person)
	if person["name"] != "Morgan Quill" || person["knownFor"] != "Directing" || len(got) < 12 || person["here"].(float64) != 3 {
		t.Fatalf("the director's page: %v here %v", got, person["here"])
	}
	// The library's first.
	for i, it := range person["titles"].([]any)[:3] {
		if m := it.(map[string]any); m["itemId"].(float64) == 0 || m["role"] != "Director" {
			t.Fatalf("title %d isn't the library's: %v", i, m)
		}
	}
	if strings.Contains(person["biography"].(string), "second paragraph") {
		t.Fatalf("the biography isn't cut to its first paragraph: %q", person["biography"])
	}
	expect(t, sam.do("GET", "/api/v1/collections/5001", nil, &col), http.StatusOK)
	if got := titlesOf(col); len(got) != 3 || col["name"] != "The Northern Coast" || col["here"].(float64) != 2 || col["total"].(float64) != 3 {
		t.Fatalf("the collection: %v here %v", got, col["here"])
	}

	// Theo (kids, PG): nothing above his limit anywhere.
	theo, _ := hw.member(t, "Theo", "kids", "")
	expect(t, theo.do("GET", "/api/v1/titles/film/812011", nil, &title), http.StatusOK)
	expect(t, theo.do("GET", "/api/v1/titles/film/812002", nil, nil), http.StatusNotFound)
	expect(t, theo.do("GET", "/api/v1/titles/film/812010", nil, nil), http.StatusNotFound)
	expect(t, theo.do("GET", fmt.Sprintf("/api/v1/people/%d", testfakes.CastID), nil, &person), http.StatusOK)
	for _, it := range person["titles"].([]any) {
		m := it.(map[string]any)
		switch m["title"] {
		case "Little Thunder", "Kite Season", "Paper Boats":
		default:
			t.Fatalf("Theo sees %v on a person's page", m["title"])
		}
	}
	if len(person["titles"].([]any)) == 0 {
		t.Fatal("Theo's person page is empty")
	}
	// Every film of The Northern Coast is 12A: there is nothing of it for him.
	expect(t, theo.do("GET", "/api/v1/collections/5001", nil, nil), http.StatusNotFound)
	// Nobody without a session.
	anon := hw.h.client()
	expect(t, anon.do("GET", "/api/v1/titles/film/812002", nil, nil), http.StatusUnauthorized)
	expect(t, anon.do("GET", fmt.Sprintf("/api/v1/people/%d", testfakes.CastID), nil, nil), http.StatusUnauthorized)
}

// TestCopyForTheHousehold (the design reviewer's ruling 3): "Your copy"
// gives the household the watching facts only. Where the file is, what it
// is called, its release group, its score and where it came from are left
// out of the answer for anyone but the owner and admins.
func TestCopyForTheHousehold(t *testing.T) {
	hw := newHouseholdWorld(t)
	id := addFilm(t, hw, 812002)
	grab(t, hw.filmWorld, id, 2)
	var film map[string]any
	waitFor(t, "Glass Harbour's import", 20*time.Second, func() bool {
		hw.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	var title map[string]any
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812002", nil, &title), http.StatusOK)
	own := title["copy"].(map[string]any)
	if own["fileName"] == "" || own["folder"] == "" || own["releaseGroup"] != "FLUX" || own["importedAt"].(float64) <= 0 ||
		own["quality"] != "Bluray-1080p" || own["source"] != "Blu-ray" || own["size"].(float64) <= 0 {
		t.Fatalf("the owner's copy: %v", own)
	}
	if film["path"] == "" || film["copy"].(map[string]any)["folder"] == "" {
		t.Fatalf("the owner's film: path %v", film["path"])
	}

	mia, miaID := hw.member(t, "Mia", "member", "")
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", miaID), map[string]any{"pages": []string{"films", "series"}, "landingPage": "films"}, nil), http.StatusOK)
	expect(t, mia.do("GET", "/api/v1/titles/film/812002", nil, &title), http.StatusOK)
	hers := title["copy"].(map[string]any)
	for _, k := range []string{"fileName", "folder", "releaseGroup", "importedFrom", "probeError"} {
		if hers[k] != "" {
			t.Errorf("Mia's copy has %s = %v", k, hers[k])
		}
	}
	if hers["score"].(float64) != 0 || hers["importedAt"].(float64) != 0 {
		t.Errorf("Mia's copy has a score or an import time: %v", hers)
	}
	// The watching facts are all there.
	if hers["quality"] != own["quality"] || hers["source"] != own["source"] || hers["size"] != own["size"] ||
		hers["resolution"] != own["resolution"] || hers["factsFrom"] != own["factsFrom"] {
		t.Errorf("Mia's copy lost a watching fact: %v, the owner's %v", hers, own)
	}
	// The film's own answer says nothing of where it is either.
	expect(t, mia.do("GET", "/api/v1/films/"+id, nil, &film), http.StatusOK)
	file := film["file"].(map[string]any)
	if film["path"] != "" || file["path"] != "" || file["sceneName"] != "" || file["releaseGroup"] != "" ||
		film["copy"].(map[string]any)["folder"] != "" {
		t.Errorf("Mia's film: path %v, file %v", film["path"], file)
	}
	if strings.Contains(fmt.Sprint(film), hw.media) || strings.Contains(fmt.Sprint(title), hw.media) {
		t.Errorf("a path is somewhere in Mia's answers")
	}
}

// TestCollectionsRow: the Films page's Collections row lists the
// collections the library has two or more films of, and every film card
// carries its TMDB id so it opens over its row.
func TestCollectionsRow(t *testing.T) {
	hw := newHouseholdWorld(t)
	addFilm(t, hw, 812001)
	rows := func() map[string]any {
		var out map[string]any
		expect(t, hw.c.do("GET", "/api/v1/library/rows?kind=film", nil, &out), http.StatusOK)
		return out
	}
	if r := rowByID(rows(), "collections"); r != nil {
		t.Fatalf("one film of a collection made a Collections row: %v", r)
	}
	addFilm(t, hw, 812002)
	addFilm(t, hw, 812003)
	addFilm(t, hw, 812012)
	r := rowByID(rows(), "collections")
	if r == nil {
		t.Fatal("no Collections row")
	}
	cards := r["items"].([]any)
	if len(cards) != 2 || r["note"] != "2 collections" {
		t.Fatalf("collections: %v", r)
	}
	// The same number here: by name.
	first, second := cards[0].(map[string]any), cards[1].(map[string]any)
	if first["title"] != "The Northern Coast" || first["badge"] != "2 of 3" || first["meta"] != "films in the library" || first["tone"] != "idle" || first["kind"] != "collection" ||
		first["href"] != "/collection/5001" || first["posterPath"] != "/cp5001.jpg" {
		t.Fatalf("first card: %v", first)
	}
	if second["title"] != "Tidewater Tales" || second["badge"] != "All 2" || second["tone"] != "ok" {
		t.Fatalf("second card: %v", second)
	}
	for _, row := range rows()["rows"].([]any) {
		for _, c := range row.(map[string]any)["items"].([]any) {
			if m := c.(map[string]any); m["kind"] == "film" && m["tmdbId"].(float64) < 812000 {
				t.Fatalf("a film card without its TMDB id: %v", m)
			}
		}
	}
	// A kids account counts only what it may see: Theo (PG) sees neither.
	theo, theoID := hw.member(t, "Theo", "kids", "")
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", theoID), map[string]any{"pages": []string{"films", "discover"}}, nil), http.StatusOK)
	var kids map[string]any
	expect(t, theo.do("GET", "/api/v1/library/rows?kind=film", nil, &kids), http.StatusOK)
	if r := rowByID(kids, "collections"); r != nil {
		t.Fatalf("Theo's Collections row: %v", r)
	}
}

// TestFilmCollectionsCatchUp: films from before v0.3.2 have no collection
// stored; one job after the upgrade reads them, and doesn't run again.
func TestFilmCollectionsCatchUp(t *testing.T) {
	hw := newHouseholdWorld(t)
	id := addFilm(t, hw, 812001)
	addFilm(t, hw, 812002)
	// As an older release left them.
	if _, err := hw.h.app.DB.SQL.Exec("UPDATE films SET collection_id = 0, collection_checked_at = 0, tagline = ''"); err != nil {
		t.Fatal(err)
	}
	if _, err := hw.h.app.DB.SQL.Exec("DELETE FROM collections"); err != nil {
		t.Fatal(err)
	}
	var title map[string]any
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812001", nil, &title), http.StatusOK)
	if col := title["collection"].(map[string]any); col["here"].(float64) != 0 && col["here"].(float64) != 1 {
		t.Fatalf("before the catch-up: %v", col)
	}
	hw.h.app.QueueFilmCollections(context.Background())
	waitFor(t, "the collections catch-up", 20*time.Second, func() bool {
		var n int
		_ = hw.h.app.DB.SQL.QueryRow("SELECT count(*) FROM films WHERE collection_checked_at = 0").Scan(&n)
		return n == 0
	})
	var f map[string]any
	expect(t, hw.c.do("GET", "/api/v1/films/"+id, nil, &f), http.StatusOK)
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812001", nil, &title), http.StatusOK)
	if col := title["collection"].(map[string]any); col["here"].(float64) != 2 || col["total"].(float64) != 3 {
		t.Fatalf("after the catch-up: %v", col)
	}
	var jobs []map[string]any
	expect(t, hw.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &jobs), http.StatusOK)
	before := 0
	for _, j := range jobs {
		if j["kind"] == "film_collections" {
			before++
		}
	}
	hw.h.app.QueueFilmCollections(context.Background())
	expect(t, hw.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &jobs), http.StatusOK)
	after := 0
	for _, j := range jobs {
		if j["kind"] == "film_collections" {
			after++
		}
	}
	if before != 1 || after != 1 {
		t.Fatalf("the catch-up ran %d times, then %d", before, after)
	}
}

// TestAddWith (field notes item 56): one click still adds with the
// defaults; the dialog's choices are sent, used and remembered per kind;
// "Add it for" and the other choices are the owner's and admins' alone.
func TestAddWith(t *testing.T) {
	hw := newHouseholdWorld(t)
	sam, samID := hw.member(t, "Sam", "member", "")
	var opts map[string]any
	expect(t, hw.c.do("GET", "/api/v1/requests/add-options?kind=film", nil, &opts), http.StatusOK)
	if opts["admin"] != true || opts["last"] != nil || len(opts["folders"].([]any)) != 1 || len(opts["profiles"].([]any)) < 2 ||
		opts["defaultProfileId"].(float64) <= 0 {
		t.Fatalf("the owner's options: %v", opts)
	}
	folder := opts["folders"].([]any)[0].(map[string]any)
	if folder["freeBytes"].(float64) <= 0 || folder["path"] == "" {
		t.Fatalf("folder: %v", folder)
	}
	names := map[string]bool{}
	for _, p := range opts["people"].([]any) {
		names[p.(map[string]any)["name"].(string)] = true
	}
	if !names["Sam"] || !names["H"] {
		t.Fatalf("people: %v", opts["people"])
	}

	// A member: their profiles only; no folders, people or admin fields.
	expect(t, sam.do("GET", "/api/v1/requests/add-options?kind=series", nil, &opts), http.StatusOK)
	if opts["admin"] != false || len(opts["folders"].([]any)) != 0 || len(opts["people"].([]any)) != 0 {
		t.Fatalf("Sam's options: %v", opts)
	}
	// "Add it for" and the admin choices are refused for anyone else, by the API.
	for _, body := range []map[string]any{
		{"kind": "film", "tmdbId": 812010, "onBehalfOf": 1},
		{"kind": "film", "tmdbId": 812010, "searchNow": false},
		{"kind": "film", "tmdbId": 812010, "monitored": false},
		{"kind": "film", "tmdbId": 812010, "rootFolderId": folder["id"]},
	} {
		expect(t, sam.do("POST", "/api/v1/requests", body, nil), http.StatusForbidden)
	}

	// The owner adds Saltmarsh for Sam, with another profile, not searched
	// for now, and asks for the choice to be remembered.
	hd := hw.profiles["HD-1080p"]
	if hd == 0 {
		for name, id := range hw.profiles {
			if name != "Any" {
				hd = id
				break
			}
		}
	}
	var created map[string]any
	expect(t, hw.c.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010, "source": "discover", "profileId": hd,
		"rootFolderId": folder["id"], "searchNow": false, "onBehalfOf": samID, "remember": true}, &created), http.StatusCreated)
	req := created["request"].(map[string]any)
	if req["user"].(map[string]any)["name"] != "Sam" || req["addedBy"] != "H" || req["profileId"].(float64) != float64(hd) || req["mine"] != false {
		t.Fatalf("the request: %v", req)
	}
	if req["status"] != "searching" {
		t.Fatalf("status = %v, want searching (followed; the next sync finds it)", req["status"])
	}
	// It is Sam's: he sees it as his, and it is in the library with that profile.
	var mine map[string]any
	expect(t, sam.do("GET", "/api/v1/requests", nil, &mine), http.StatusOK)
	if rs := mine["requests"].([]any); len(rs) != 1 || rs[0].(map[string]any)["mine"] != true || rs[0].(map[string]any)["addedBy"] != "H" {
		t.Fatalf("Sam's requests: %v", rs)
	}
	var title map[string]any
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812010", nil, &title), http.StatusOK)
	var film map[string]any
	expect(t, hw.c.do("GET", "/api/v1/films/"+jsonNum(title["itemId"].(float64)), nil, &film), http.StatusOK)
	if film["profileId"].(float64) != float64(hd) || film["monitored"] != true {
		t.Fatalf("the film: profile %v monitored %v", film["profileId"], film["monitored"])
	}
	// No search was started for it.
	var jobs []map[string]any
	expect(t, hw.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &jobs), http.StatusOK)
	for _, j := range jobs {
		if j["kind"] == "film_search" {
			t.Fatalf("a search was started with Search off: %v", j)
		}
	}
	// Remembered for films, not for series.
	expect(t, hw.c.do("GET", "/api/v1/requests/add-options?kind=film", nil, &opts), http.StatusOK)
	last := opts["last"].(map[string]any)
	if last["profileId"].(float64) != float64(hd) || last["searchNow"] != false || last["rootFolderId"].(float64) != folder["id"].(float64) {
		t.Fatalf("last choice: %v", last)
	}
	expect(t, hw.c.do("GET", "/api/v1/requests/add-options?kind=series", nil, &opts), http.StatusOK)
	if opts["last"] != nil {
		t.Fatalf("series remembered a film's choice: %v", opts["last"])
	}
	// One click (no choices) doesn't overwrite what was remembered.
	expect(t, hw.c.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812006, "source": "discover"}, &created), http.StatusCreated)
	if created["request"].(map[string]any)["status"] != "searching" {
		t.Fatalf("one click: %v", created["request"])
	}
	expect(t, hw.c.do("GET", "/api/v1/requests/add-options?kind=film", nil, &opts), http.StatusOK)
	if opts["last"].(map[string]any)["searchNow"] != false {
		t.Fatalf("one click overwrote the last choice: %v", opts["last"])
	}

	// Not followed: in the library, nothing looks for it, and it stays so.
	expect(t, hw.c.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812012, "monitored": false}, &created), http.StatusCreated)
	req = created["request"].(map[string]any)
	if req["status"] != "approved" || !strings.Contains(req["next"].(string), "not followed") {
		t.Fatalf("not followed: %v", req)
	}
	expect(t, hw.c.do("GET", "/api/v1/titles/film/812012", nil, &title), http.StatusOK)
	expect(t, hw.c.do("GET", "/api/v1/films/"+jsonNum(title["itemId"].(float64)), nil, &film), http.StatusOK)
	if film["monitored"] != false {
		t.Fatalf("the film is followed: %v", film["monitored"])
	}

	// A series with one season picked and future seasons off.
	expect(t, hw.c.do("POST", "/api/v1/requests", map[string]any{"kind": "series", "tmdbId": 91003, "seasons": []int{2}, "futureSeasons": false,
		"searchNow": false}, &created), http.StatusCreated)
	expect(t, hw.c.do("GET", "/api/v1/titles/series/91003", nil, &title), http.StatusOK)
	var series map[string]any
	expect(t, hw.c.do("GET", "/api/v1/series/"+jsonNum(title["itemId"].(float64)), nil, &series), http.StatusOK)
	if series["monitorNew"] != "none" {
		t.Fatalf("future seasons are followed: %v", series["monitorNew"])
	}
	for _, se := range series["seasons"].([]any) {
		m := se.(map[string]any)
		if want := m["number"].(float64) == 2; m["monitored"] != want {
			t.Fatalf("season %v monitored %v", m["number"], m["monitored"])
		}
	}

	// A folder of the wrong kind, and someone who isn't in the household.
	expect(t, hw.c.do("POST", "/api/v1/requests", map[string]any{"kind": "series", "tmdbId": 91002, "rootFolderId": folder["id"]}, nil), http.StatusUnprocessableEntity)
	expect(t, hw.c.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812005, "onBehalfOf": 9999}, nil), http.StatusUnprocessableEntity)

	// Approve with…: Sam asks; the owner approves with another profile and
	// without a search.
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812005}, &created), http.StatusCreated)
	rid := jsonNum(created["request"].(map[string]any)["id"].(float64))
	var approved map[string]any
	expect(t, hw.c.do("POST", "/api/v1/requests/"+rid+"/approve", map[string]any{"profileId": hd, "searchNow": false}, &approved), http.StatusOK)
	if approved["status"] != "searching" || approved["profileId"].(float64) != float64(hd) {
		t.Fatalf("approve with: %v", approved)
	}
	expect(t, hw.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &jobs), http.StatusOK)
	searches := 0
	for _, j := range jobs {
		if j["kind"] == "film_search" {
			searches++
		}
	}
	// Only Copper Moon's one-click add searched.
	if searches != 1 {
		t.Fatalf("%d film searches, want 1", searches)
	}
}
