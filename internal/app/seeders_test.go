package app_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestMinSeedersEndToEnd (v0.2.1): the indexer's own minimum seeders now
// counts (field notes item 23) alongside the profile's (item 24); the
// automatic search grabs nothing under it and says why in Discover, while
// a manual search still lists the release and Override grabs it.
func TestMinSeedersEndToEnd(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases, nil)

	var ixs []map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers", nil, &ixs), http.StatusOK)
	if len(ixs) != 1 || ixs[0]["name"] != "Lighthouse" {
		t.Fatalf("indexers = %v", ixs)
	}
	expect(t, w.c.do("PUT", "/api/v1/indexers/"+jsonNum(ixs[0]["id"].(float64)), map[string]any{
		"name": "Lighthouse", "kind": "torznab", "url": w.torznab.URL, "apiKey": "ixkey-torznab", "priority": 25,
		"enabled": true, "enableRss": true, "enableSearch": true, "categories": []int{2000}, "minSeeders": 100,
	}, nil), http.StatusOK)

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{
		"tmdbId": 812001, "profileId": w.profiles["Best Quality"], "monitored": true, "search": true,
	}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))

	// The automatic search grabs nothing; Discover says why.
	var ask []map[string]any
	waitFor(t, "the search note", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/requests/search?term=Northlight", nil, &ask)
		for _, a := range ask {
			if a["kind"] == "film" && a["searchNote"] != nil {
				return true
			}
		}
		return false
	})
	for _, a := range ask {
		if a["kind"] != "film" || a["tmdbId"].(float64) != 812001 {
			continue
		}
		if a["searchNote"] != "needs 100+ seeders · the best had 40" || a["note"] != "on its way · needs 100+ seeders · the best had 40" {
			t.Errorf("Discover: searchNote %q, note %q", a["searchNote"], a["note"])
		}
	}
	// A household member sees only "on its way": the reason can name an
	// indexer or a profile, which members never see.
	expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": "Sam", "username": "sam", "email": "sam@home.lan",
		"role": "member", "password": "a long local password sam"}, nil), http.StatusCreated)
	sam := w.h.client()
	expect(t, sam.do("POST", "/api/v1/auth/login", map[string]any{"username": "sam", "password": "a long local password sam"}, nil), http.StatusOK)
	var memberAsk []map[string]any
	expect(t, sam.do("GET", "/api/v1/requests/search?term=Northlight", nil, &memberAsk), http.StatusOK)
	seen := false
	for _, a := range memberAsk {
		if a["kind"] == "film" && a["tmdbId"].(float64) == 812001 {
			seen = true
			if _, has := a["searchNote"]; has || a["note"] != "on its way · being searched for" {
				t.Errorf("member: searchNote %v, note %q", a["searchNote"], a["note"])
			}
		}
	}
	if !seen {
		t.Errorf("the member's search doesn't list Northlight: %v", memberAsk)
	}

	var q struct{ Items []map[string]any }
	expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
	if len(q.Items) != 0 {
		t.Fatalf("the automatic search grabbed %v", q.Items)
	}

	// The manual search lists the remux with the indexer's reason.
	var res struct {
		Decisions []struct {
			Candidate  struct{ Title, DownloadURL, GUID string }
			MinSeeders int
			Rejections []struct {
				Code, Message string
				Permanent     bool
			}
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	const remux = "Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR"
	found := false
	for _, d := range res.Decisions {
		if d.Candidate.Title != remux {
			continue
		}
		found = true
		if d.MinSeeders != 100 || len(d.Rejections) != 1 || d.Rejections[0].Code != "min_seeders" || d.Rejections[0].Permanent ||
			d.Rejections[0].Message != "Only 40 seeders; indexer Lighthouse needs at least 100" {
			t.Errorf("remux decision = %+v", d)
		}
	}
	if !found {
		t.Fatalf("the manual search doesn't list the remux: %+v", res.Decisions)
	}
	// Override: grab it by hand anyway.
	var item map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/2"}, &item), http.StatusCreated)
	if item["title"] != remux {
		t.Errorf("override grab = %v", item)
	}
}

// TestProfileDefaultsAPI: a new install adds films with HD-1080p and
// series with TV HD-1080p; the owner can pick others.
func TestProfileDefaultsAPI(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	var d map[string]float64
	expect(t, w.c.do("GET", "/api/v1/profiles/defaults", nil, &d), http.StatusOK)
	if int64(d["filmProfileId"]) != w.profiles["HD-1080p"] || int64(d["seriesProfileId"]) != w.profiles["TV HD-1080p"] {
		t.Fatalf("defaults = %v, profiles %v", d, w.profiles)
	}
	var all []map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles", nil, &all), http.StatusOK)
	for _, p := range all {
		if p["name"] == "HD-1080p" && p["minSeeders"].(float64) != 20 {
			t.Errorf("HD-1080p min seeders = %v", p["minSeeders"])
		}
	}
	var music []map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles?kind=music", nil, &music), http.StatusOK)
	expect(t, w.c.do("PUT", "/api/v1/profiles/defaults", map[string]any{"filmProfileId": music[0]["id"], "seriesProfileId": 0}, nil), http.StatusUnprocessableEntity)
	expect(t, w.c.do("PUT", "/api/v1/profiles/defaults", map[string]any{"filmProfileId": w.profiles["Best Quality"], "seriesProfileId": w.profiles["Anime 1080p"]}, &d), http.StatusOK)
	if int64(d["filmProfileId"]) != w.profiles["Best Quality"] {
		t.Errorf("saved defaults = %v", d)
	}
	// A profile's minimum is validated in plain words.
	var p map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles/"+jsonNum(float64(w.profiles["Any"])), nil, &p), http.StatusOK)
	if p["minSeeders"].(float64) != 5 {
		t.Errorf("Any min seeders = %v", p["minSeeders"])
	}
	p["minSeeders"] = 5000
	expect(t, w.c.do("PUT", "/api/v1/profiles/"+jsonNum(float64(w.profiles["Any"])), p, nil), http.StatusUnprocessableEntity)
}

// TestRequestedTitleNotesTooFewSeeders (v0.2.1): the owner asks for a film
// from Discover (no profile named), so it gets the default HD-1080p (20+
// seeders); its only torrent has 15, nothing is grabbed, and Discover says
// why.
func TestRequestedTitleNotesTooFewSeeders(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{{Title: "Wren.2025.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 6 << 30, Age: 80 * time.Hour, Seeders: 15, TMDbID: 812007}}
	w := newFilmWorld(t, rels, nil)
	var created map[string]any
	expect(t, w.c.do("POST", "/api/v1/requests", map[string]any{"kind": "film", "tmdbId": 812007, "source": "discover"}, &created), http.StatusCreated)
	var ask []map[string]any
	waitFor(t, "the search note", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/requests/search?term=Wren", nil, &ask)
		for _, a := range ask {
			if a["tmdbId"].(float64) == 812007 && a["searchNote"] != nil {
				return true
			}
		}
		return false
	})
	for _, a := range ask {
		if a["tmdbId"].(float64) == 812007 && a["searchNote"] != "needs 20+ seeders · the best had 15" {
			t.Errorf("searchNote %q, note %q, request %v", a["searchNote"], a["note"], a["request"])
		}
	}
}

// TestNewMemberGetsTheDefaultProfiles (v0.2.1): on a new install a member
// (and a kids account, when there's no Kids profile) may use the film and
// series defaults, and asks with the one for the kind. Before v0.2.1 they
// got the first profile by name, which is now Anime 1080p.
func TestNewMemberGetsTheDefaultProfiles(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	hd, tv := w.profiles["HD-1080p"], w.profiles["TV HD-1080p"]
	for _, role := range []string{"member", "kids"} {
		name := map[string]string{"member": "mia", "kids": "theo"}[role]
		var u map[string]any
		expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": name, "username": name, "email": name + "@home.lan",
			"role": role, "password": "a long local password " + name}, &u), http.StatusCreated)
		allowed, _ := u["allowedProfiles"].([]any)
		if len(allowed) != 2 || int64(allowed[0].(float64)) != hd || int64(allowed[1].(float64)) != tv {
			t.Errorf("%s: allowed profiles %v, want HD-1080p %d and TV HD-1080p %d", role, allowed, hd, tv)
		}
	}
	mia := w.h.client()
	expect(t, mia.do("POST", "/api/v1/auth/login", map[string]any{"username": "mia", "password": "a long local password mia"}, nil), http.StatusOK)
	for _, c := range []struct {
		kind string
		tmdb int
		want int64
	}{{"film", 812004, hd}, {"series", 91002, tv}} {
		var created struct {
			Request struct{ ProfileID int64 }
		}
		expect(t, mia.do("POST", "/api/v1/requests", map[string]any{"kind": c.kind, "tmdbId": c.tmdb}, &created), http.StatusCreated)
		if created.Request.ProfileID != c.want {
			t.Errorf("%s request profile %d, want %d", c.kind, created.Request.ProfileID, c.want)
		}
	}
}
