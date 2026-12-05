package app_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// useDefinitions copies fixture definitions into the owner's folder and
// reloads them.
func (w *indexerWorld) useDefinitions(t *testing.T, ids ...string) {
	t.Helper()
	dir := filepath.Join(w.h.dir, "definitions")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		b, err := os.ReadFile("../../testdata/cardigann/definitions/" + id + ".yml")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".yml"), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	expect(t, w.c.do("POST", "/api/v1/indexers/definitions/reload", nil, nil), http.StatusOK)
}

func fixturePage(t *testing.T, site, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("../../testdata/cardigann/fixtures", site, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Field notes item 62: a failed "Test and save" names the step it stopped
// at (the site couldn't be reached, sign-in refused, a captcha, a browser
// challenge) with the fix, and an indexer can be saved untested only
// switched off.
func TestAddIndexerSteps(t *testing.T) {
	w := newIndexerWorld(t)
	w.useDefinitions(t, "pier", "lockkeeper")
	add := func(body map[string]any, status int) map[string]any {
		t.Helper()
		in := map[string]any{"priority": 25, "enabled": true, "enableRss": true, "enableSearch": true, "categories": []int{2000}}
		for k, v := range body {
			in[k] = v
		}
		var out map[string]any
		expect(t, w.c.do("POST", "/api/v1/indexers", in, &out), status)
		return out
	}
	step := func(t *testing.T, p map[string]any, want, title, detail, fix string) {
		t.Helper()
		if p["step"] != want || p["title"] != title || !strings.Contains(fmt.Sprint(p["detail"]), detail) || !strings.Contains(fmt.Sprint(p["fix"]), fix) {
			t.Errorf("problem %v\nwant step %q, %q, detail with %q, fix with %q", p, want, title, detail, fix)
		}
		if p["fields"] != nil {
			t.Errorf("a step's problem marks fields: %v", p["fields"])
		}
	}

	// Couldn't reach the site: a port nothing listens on.
	dead := testfakes.RefusedAddr(t)
	p := add(map[string]any{"name": "Gull", "kind": "torznab", "url": "http://" + dead, "apiKey": "k"}, http.StatusUnprocessableEntity)
	step(t, p, "unreachable", "Couldn't reach the site", "Gull didn't answer at "+dead+" (connection refused).", "and your VPN")

	// Saved untested: only switched off, which the server enforces.
	p = add(map[string]any{"name": "Gull", "kind": "torznab", "url": "http://" + dead, "apiKey": "k", "skipTest": true}, http.StatusUnprocessableEntity)
	if !strings.Contains(fmt.Sprint(p["fields"]), "enabled") || !strings.Contains(fmt.Sprint(p["detail"]), "saved switched off") {
		t.Errorf("an untested save switched on: %v", p)
	}
	ix := add(map[string]any{"name": "Gull", "kind": "torznab", "url": "http://" + dead, "apiKey": "k", "skipTest": true, "enabled": false}, http.StatusCreated)
	st := status(ix)
	if ix["enabled"] != false || st["state"] != "disabled" || st["disabledAt"].(float64) == 0 {
		t.Errorf("saved switched off: enabled %v, status %v", ix["enabled"], st)
	}

	// Sign-in refused: Newznab with a wrong key, and a Cardigann site with a
	// cookie that doesn't work.
	nzb := testfakes.NewIndexer(false, "good-key", northlightReleases)
	t.Cleanup(nzb.Close)
	p = add(map[string]any{"name": "Jetty", "kind": "newznab", "url": nzb.URL, "apiKey": "wrong"}, http.StatusUnprocessableEntity)
	step(t, p, "signin", "Sign-in refused", "Jetty rejected the API key", "Check the API key")
	pier := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		u, _ := r.Cookie("uid")
		pw, _ := r.Cookie("pass")
		rw.Header().Set("Content-Type", "text/html")
		switch {
		case r.URL.Path == "/signin.php":
			_, _ = rw.Write(fixturePage(t, "pier", "signin.html"))
		case u == nil || pw == nil || u.Value != "7" || pw.Value != "abc123":
			http.Redirect(rw, r, "/signin.php", http.StatusFound)
		case r.URL.Path == "/my.php":
			_, _ = rw.Write(fixturePage(t, "pier", "my.html"))
		default:
			_, _ = rw.Write(fixturePage(t, "pier", "browse.html"))
		}
	}))
	t.Cleanup(pier.Close)
	p = add(map[string]any{"name": "Pier", "kind": "cardigann", "definitionId": "pier", "url": pier.URL,
		"settings": map[string]string{"cookie": "uid=7; pass=wrong"}}, http.StatusUnprocessableEntity)
	step(t, p, "signin", "Sign-in refused", "Pier's login cookie no longer works", "Sign in to Pier in your browser and paste a fresh cookie")

	// A captcha at sign-in: the owner's cookie from their browser stands in
	// for the session, and is kept as it.
	var signIns int
	lock := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "text/html")
		if ck, err := r.Cookie("lk_session"); err == nil && ck.Value == "from-the-browser" && r.URL.Path == "/browse.php" {
			_, _ = rw.Write([]byte(`<table><tr class="row"><td><a class="n">Northlight.2024.1080p.BluRay.x264-NTb</a><a class="dl" href="/dl/1">get</a></td></tr></table>`))
			return
		}
		signIns++
		_, _ = rw.Write(fixturePage(t, "lockkeeper", "login.html"))
	}))
	t.Cleanup(lock.Close)
	lk := map[string]any{"name": "Lockkeeper", "kind": "cardigann", "definitionId": "lockkeeper", "url": lock.URL,
		"settings": map[string]string{"username": "owner", "password": "pw"}}
	p = add(lk, http.StatusUnprocessableEntity)
	step(t, p, "captcha", "The site asks for a captcha", "Lockkeeper shows a captcha at sign-in", "paste its cookie under Cookie")
	lk["cookie"] = "lk_session=from-the-browser"
	signIns = 0
	ix = add(lk, http.StatusCreated)
	if signIns != 0 {
		t.Errorf("the test signed in %d times with the browser's cookie", signIns)
	}
	found, res, err := w.h.app.Indexers.Search(context.Background(), newznab.Query{Type: "search", Q: "Northlight"}, indexers.Filter{})
	if err != nil || len(res) != 1 || res[0].Error != "" || len(found) != 1 {
		t.Errorf("search with the saved cookie: %v %+v %d", err, res, len(found))
	}
	// An edit keeps the cookie: it is the session.
	id := int64(ix["id"].(float64))
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/indexers/%d", id), map[string]any{"name": "Lockkeeper", "kind": "cardigann", "url": lock.URL,
		"priority": 20, "enabled": true, "enableRss": true, "enableSearch": true, "categories": []int{2000}}, nil), http.StatusOK)
	if _, res, _ := w.h.app.Indexers.Search(context.Background(), newznab.Query{Type: "search", Q: "Northlight"}, indexers.Filter{}); len(res) != 1 || res[0].Error != "" {
		t.Errorf("search after an edit: %+v", res)
	}

	// A browser challenge with FlareSolverr off for the indexer, then on but
	// not set up: each says which.
	lh := testfakes.NewIndexer(true, "lh-key", northlightReleases)
	t.Cleanup(lh.Close)
	site := httptest.NewServer(&testfakes.Challenge{Next: lh.Handler(), Clearance: "cf-ok", UserAgent: "Mozilla/5.0 (FakeBrowser)"})
	t.Cleanup(site.Close)
	p = add(map[string]any{"name": "Lighthouse", "kind": "torznab", "url": site.URL, "apiKey": "lh-key"}, http.StatusUnprocessableEntity)
	step(t, p, "challenge", "Stopped at the site's browser check", "this indexer doesn't go through FlareSolverr", "Tick Route through FlareSolverr")
	p = add(map[string]any{"name": "Lighthouse", "kind": "torznab", "url": site.URL, "apiKey": "lh-key", "flaresolverr": true}, http.StatusUnprocessableEntity)
	step(t, p, "challenge", "Stopped at the site's browser check", "FlareSolverr isn't set up", "under Search and FlareSolverr")
	add(map[string]any{"name": "Lighthouse", "kind": "torznab", "url": site.URL, "apiKey": "lh-key", "flaresolverr": true,
		"skipTest": true, "enabled": false}, http.StatusCreated)

	// FlareSolverr's ping says the same: not set up.
	var ping map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers/flaresolverr/ping", nil, &ping), http.StatusOK)
	if ping["state"] != "not_set_up" {
		t.Errorf("ping %v", ping)
	}

	// Anything else reads as before, on the address.
	broken := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		http.Error(rw, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	p = add(map[string]any{"name": "Breakwater", "kind": "torznab", "url": broken.URL, "apiKey": "k"}, http.StatusUnprocessableEntity)
	if p["step"] != nil || !strings.Contains(fmt.Sprint(p["fields"]), "The indexer didn't pass its test: had a server error") {
		t.Errorf("other failure %v", p)
	}
}

// The picker's "needs FlareSolverr" reads Prowlarr's info_flaresolverr
// note as well as StayArrwhile's own key (item 62).
func TestDefinitionsSayFlareSolverr(t *testing.T) {
	w := newIndexerWorld(t)
	var list map[string]any
	expect(t, w.c.do("GET", "/api/v1/indexers/definitions", nil, &list), http.StatusOK)
	got := map[string]any{}
	for _, d := range list["definitions"].([]any) {
		m := d.(map[string]any)
		got[m["id"].(string)] = m["flaresolverr"]
	}
	for id, want := range map[string]bool{"ext-to": true, "1337x": true, "yts": false} {
		if got[id] != want {
			t.Errorf("%s: flaresolverr %v, want %v", id, got[id], want)
		}
	}
}
