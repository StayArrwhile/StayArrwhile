package app_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

// TestPageAccess (field notes F7, v0.2.1; F25, v0.3.0): a new member may
// open Discover, Requests and Home only and lands on Home; the APIs behind every other
// page answer 403 in plain words; switching a page on opens its APIs; and
// the owner sees everything.
func TestPageAccess(t *testing.T) {
	w := newFilmWorld(t, northlightReleases, nil)
	t.Parallel()
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": false, "search": false}, &film), http.StatusCreated)
	fid := jsonNum(film["id"].(float64))

	newUser := func(name, role string) (string, map[string]any) {
		t.Helper()
		var u map[string]any
		expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": name, "username": strings.ToLower(name),
			"email": strings.ToLower(name) + "@home.lan", "role": role, "password": "a long local password " + strings.ToLower(name)}, &u), http.StatusCreated)
		return jsonNum(u["id"].(float64)), u
	}
	pagesOf := func(m map[string]any) []string {
		out := []string{}
		for _, p := range m["pages"].([]any) {
			out = append(out, p.(string))
		}
		return out
	}
	uid, u := newUser("Sam", "member")
	_, kid := newUser("Theo", "kids")
	for who, acc := range map[string]map[string]any{"member": u, "kids": kid} {
		if got := pagesOf(acc); !reflect.DeepEqual(got, []string{"discover", "requests", "overview"}) || acc["landingPage"] != "overview" {
			t.Errorf("%s defaults: pages %v, landing %v", who, got, acc["landingPage"])
		}
	}
	sam := w.h.client()
	expect(t, sam.do("POST", "/api/v1/auth/login", map[string]any{"username": "sam", "password": "a long local password sam"}, nil), http.StatusOK)
	var me map[string]any
	expect(t, sam.do("GET", "/api/v1/auth/me", nil, &me), http.StatusOK)
	if got := pagesOf(me); !reflect.DeepEqual(got, []string{"discover", "requests", "overview"}) || me["landingPage"] != "overview" {
		t.Errorf("me: pages %v, landing %v", got, me["landingPage"])
	}

	gated := []struct{ method, path, page string }{
		{"GET", "/api/v1/films", "Films"}, {"GET", "/api/v1/films/" + fid, "Films"}, {"GET", "/api/v1/films/genres", "Films"},
		{"GET", "/api/v1/banner?kind=film", "Films"},
		{"GET", "/api/v1/series", "Series"}, {"GET", "/api/v1/series/1", "Series"}, {"GET", "/api/v1/series/1/episodes", "Series"},
		{"GET", "/api/v1/banner?kind=series", "Series"},
		{"GET", "/api/v1/music/artists", "Music"}, {"GET", "/api/v1/music/artists/1", "Music"}, {"GET", "/api/v1/music/albums/1", "Music"},
		{"GET", "/api/v1/music/albums/wanted", "Music"},
		{"GET", "/api/v1/forecast", "Coming up"},
		{"GET", "/api/v1/library/rows?kind=film", "Films"}, {"GET", "/api/v1/library/rows?kind=series", "Series"},
		{"GET", "/api/v1/library/rows?kind=music", "Music"},
	}
	for _, g := range gated {
		var prob map[string]any
		expect(t, sam.do(g.method, g.path, nil, &prob), http.StatusForbidden)
		if d, _ := prob["detail"].(string); !strings.Contains(d, "can't open "+g.page) || prob["fix"] == "" {
			t.Errorf("%s %s: problem %v", g.method, g.path, prob)
		}
		// The owner opens every one of them.
		if resp := w.c.do(g.method, g.path, nil, nil); resp.StatusCode == http.StatusForbidden {
			t.Errorf("owner: %s %s answered 403", g.method, g.path)
		}
	}

	// Discover's lookups and the request flow work with the defaults.
	expect(t, sam.do("GET", "/api/v1/discover", nil, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/discover/rows/trending-film", nil, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/discover/titles/film/812004", nil, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/requests/search?term=Halcyon", nil, nil), http.StatusOK)
	var created struct {
		Request struct{ ID int64 }
	}
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812004}, &created), http.StatusCreated)
	expect(t, sam.do("GET", "/api/v1/requests", nil, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/requests/"+jsonNum(float64(created.Request.ID)), nil, nil), http.StatusOK)
	// ⌘K and the sidebar counts show nothing from the closed pages.
	var found map[string][]any
	expect(t, sam.do("GET", "/api/v1/search?q=Northlight", nil, &found), http.StatusOK)
	if len(found["library"]) != 0 || len(found["series"]) != 0 || len(found["artists"]) != 0 {
		t.Errorf("⌘K for a member without Films: %v", found)
	}
	var sum struct {
		Counts struct{ Films, Series, Artists, Forecast int }
	}
	expect(t, sam.do("GET", "/api/v1/system/summary", nil, &sum), http.StatusOK)
	if sum.Counts.Films != 0 {
		t.Errorf("sidebar film count %d for a member without Films", sum.Counts.Films)
	}

	// The owner switches Films on and lands Sam there.
	var patched map[string]any
	expect(t, w.c.do("PATCH", "/api/v1/users/"+uid, map[string]any{"pages": []string{"films", "discover", "requests"}, "landingPage": "films"}, &patched), http.StatusOK)
	if got := pagesOf(patched); !reflect.DeepEqual(got, []string{"discover", "requests", "films"}) || patched["landingPage"] != "films" {
		t.Errorf("after the switch: pages %v, landing %v", got, patched["landingPage"])
	}
	expect(t, sam.do("GET", "/api/v1/films", nil, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/films/"+fid, nil, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/series", nil, nil), http.StatusForbidden)
	expect(t, sam.do("GET", "/api/v1/search?q=Northlight", nil, &found), http.StatusOK)
	if len(found["library"]) != 1 {
		t.Errorf("⌘K with Films on: %v", found["library"])
	}
	expect(t, sam.do("GET", "/api/v1/auth/me", nil, &me), http.StatusOK)
	if me["landingPage"] != "films" {
		t.Errorf("me landing %v, want films", me["landingPage"])
	}

	// Without Requests, asking from Discover still works; the list doesn't.
	expect(t, w.c.do("PATCH", "/api/v1/users/"+uid, map[string]any{"pages": []string{"discover"}}, &patched), http.StatusOK)
	if patched["landingPage"] != "discover" {
		t.Errorf("switching the landing page off should land on the first page left, got %v", patched["landingPage"])
	}
	expect(t, sam.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812010}, nil), http.StatusCreated)
	expect(t, sam.do("GET", "/api/v1/requests", nil, nil), http.StatusForbidden)
	expect(t, sam.do("POST", "/api/v1/requests/"+jsonNum(float64(created.Request.ID))+"/approve", map[string]any{}, nil), http.StatusForbidden)

	// Plain-words validation, and members can't change their own pages.
	for _, bad := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"pages": []string{}}, "pages"},
		{map[string]any{"pages": []string{"discover", "attic"}}, "pages"},
		{map[string]any{"pages": []string{"discover"}, "landingPage": "films"}, "landingPage"},
	} {
		var prob map[string]any
		expect(t, w.c.do("PATCH", "/api/v1/users/"+uid, bad.body, &prob), http.StatusUnprocessableEntity)
		if !strings.Contains(jsonString(prob), `"field":"`+bad.field+`"`) {
			t.Errorf("%v: problem %v doesn't name %s", bad.body, prob, bad.field)
		}
	}
	expect(t, sam.do("PATCH", "/api/v1/users/me", map[string]any{"pages": []string{"discover", "films"}}, nil), http.StatusForbidden)

	// The owner sees every page and lands on the Overview.
	var ownerMe map[string]any
	expect(t, w.c.do("GET", "/api/v1/auth/me", nil, &ownerMe), http.StatusOK)
	if got := pagesOf(ownerMe); len(got) != 7 || ownerMe["landingPage"] != "overview" {
		t.Errorf("owner: pages %v, landing %v", got, ownerMe["landingPage"])
	}
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
