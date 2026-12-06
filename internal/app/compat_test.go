package app_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// keysOf returns the top-level keys of a JSON object.
func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// contract checks that got has every key the Radarr fixture has.
func contract(t *testing.T, name string, got map[string]any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "compat", "radarr", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]any
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatalf("%s fixture: %v", name, err)
	}
	var missing []string
	for k := range want {
		if _, ok := got[k]; !ok {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%s: missing Radarr fields %v (have %v)", name, missing, keysOf(got))
	}
}

func apiKey(t *testing.T, c *client) string {
	t.Helper()
	var secret struct{ Key string }
	expect(t, c.do("POST", "/api/v1/settings/apikey/reveal", nil, &secret), http.StatusOK)
	return secret.Key
}

// TestRadarrCompat drives the compat API the way Recyclarr and request
// apps do, with the API key only.
func TestRadarrCompat(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases, nil)
	key := apiKey(t, w.c)
	tool := w.h.client()
	tool.key = key
	anon := w.h.client()

	// Unauthenticated callers get a 401; both prefixes work with the key.
	expect(t, anon.do("GET", "/api/v3/system/status", nil, nil), http.StatusUnauthorized)
	var status map[string]any
	expect(t, tool.do("GET", "/api/v3/system/status", nil, &status), http.StatusOK)
	contract(t, "system_status", status)
	if status["appName"] != "Radarr" || !strings.HasPrefix(status["version"].(string), "5.") {
		t.Fatalf("status = %v", status)
	}
	expect(t, tool.do("GET", "/radarr/api/v3/system/status", nil, &status), http.StatusOK)

	// Quality definitions: read, then bulk update as Recyclarr does.
	var defs []map[string]any
	expect(t, tool.do("GET", "/api/v3/qualitydefinition", nil, &defs), http.StatusOK)
	contract(t, "qualitydefinition", defs[0])
	for _, d := range defs {
		if d["title"] == "Bluray-1080p" {
			d["minSize"] = 50.4
			d["maxSize"] = nil
			d["preferredSize"] = 399.0
		}
	}
	expect(t, tool.do("PUT", "/api/v3/qualitydefinition/update", defs, &defs), http.StatusOK)
	for _, d := range defs {
		if d["title"] == "Bluray-1080p" && (d["minSize"] != 50.4 || d["maxSize"] != nil) {
			t.Fatalf("definition not updated: %v", d)
		}
	}

	// Custom formats in Radarr's API shape (fields as a name/value list).
	cf := `{"name":"HDR10+ Boost","includeCustomFormatWhenRenaming":false,"specifications":[{"name":"HDR","implementation":"ReleaseTitleSpecification","negate":false,"required":true,"fields":[{"name":"value","value":"\\bHDR(\\b|\\d)"}]}]}`
	var created map[string]any
	expect(t, tool.do("POST", "/api/v3/customformat", json.RawMessage(cf), &created), http.StatusCreated)
	contract(t, "customformat", created)
	cfID := created["id"].(float64)
	spec := created["specifications"].([]any)[0].(map[string]any)
	if spec["implementationName"] != "Release Title" || spec["fields"].([]any)[0].(map[string]any)["value"] != `\bHDR(\b|\d)` {
		t.Fatalf("spec = %v", spec)
	}
	created["specifications"].([]any)[0].(map[string]any)["negate"] = false
	expect(t, tool.do("PUT", "/api/v3/customformat/"+jsonNum(cfID), created, nil), http.StatusAccepted)
	var cfs []map[string]any
	expect(t, tool.do("GET", "/api/v3/customformat", nil, &cfs), http.StatusOK)
	if len(cfs) != 7 { // the four v0.2.1 video formats, Upscaled and Interpolated (v0.4.5), and this one
		t.Fatalf("formats = %v", cfs)
	}

	// Quality profile: score the format and save; the engine sees it.
	var profiles []map[string]any
	expect(t, tool.do("GET", "/api/v3/qualityprofile", nil, &profiles), http.StatusOK)
	var uhd map[string]any
	for _, p := range profiles {
		if p["name"] == "UHD-2160p" {
			uhd = p
		}
	}
	contract(t, "qualityprofile", uhd)
	for _, fi := range uhd["formatItems"].([]any) {
		fi.(map[string]any)["score"] = 1500
	}
	uhd["minFormatScore"] = 10
	expect(t, tool.do("PUT", "/api/v3/qualityprofile/"+jsonNum(uhd["id"].(float64)), uhd, &uhd), http.StatusAccepted)
	var native map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles/"+jsonNum(uhd["id"].(float64)), nil, &native), http.StatusOK)
	if native["formatScores"].(map[string]any)[jsonNum(cfID)] != 1500.0 || native["minFormatScore"] != 10.0 {
		t.Fatalf("native profile = %v", native)
	}
	if native["minSeeders"] != 20.0 {
		t.Errorf("a Radarr-shaped save reset the minimum seeders: %v", native["minSeeders"])
	}
	// A new profile from the schema, as Recyclarr creates one.
	var schema map[string]any
	expect(t, tool.do("GET", "/api/v3/qualityprofile/schema", nil, &schema), http.StatusOK)
	schema["name"] = "TRaSH UHD"
	for _, it := range schema["items"].([]any) {
		m := it.(map[string]any)
		if q, ok := m["quality"].(map[string]any); ok && q["name"] == "Remux-2160p" {
			m["allowed"] = true
			schema["cutoff"] = q["id"]
		}
	}
	expect(t, tool.do("POST", "/api/v3/qualityprofile", schema, &created), http.StatusCreated)
	if created["name"] != "TRaSH UHD" {
		t.Fatalf("created profile = %v", created)
	}

	// Naming round-trips into the film pattern.
	var naming map[string]any
	expect(t, tool.do("GET", "/api/v3/config/naming", nil, &naming), http.StatusOK)
	contract(t, "config_naming", naming)
	naming["standardMovieFormat"] = "{Movie Title} ({Release Year}) {Edition Tags} [{Quality Full}]"
	expect(t, tool.do("PUT", "/api/v3/config/naming", naming, nil), http.StatusAccepted)
	var mm map[string]any
	expect(t, w.c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
	if got := mm["settings"].(map[string]any)["filmPattern"]; got != "{Movie Title} ({Release Year})/{Movie Title} ({Release Year}) {Edition Tags} [{Quality Full}]" {
		t.Fatalf("film pattern = %v", got)
	}

	// Request apps: root folders, lookup, add with search, then the movie.
	var roots []map[string]any
	expect(t, tool.do("GET", "/api/v3/rootfolder", nil, &roots), http.StatusOK)
	if len(roots) != 1 {
		t.Fatalf("roots = %v", roots)
	}
	var look []map[string]any
	expect(t, tool.do("GET", "/api/v3/movie/lookup?term=Northlight", nil, &look), http.StatusOK)
	contract(t, "movie_lookup", look[0])
	var movie map[string]any
	expect(t, tool.do("POST", "/api/v3/movie", map[string]any{
		"title": "Northlight", "tmdbId": 812001, "qualityProfileId": native["id"], "rootFolderPath": roots[0]["path"],
		"monitored": true, "minimumAvailability": "released", "addOptions": map[string]any{"searchForMovie": false},
	}, &movie), http.StatusCreated)
	contract(t, "movie", movie)
	var tag map[string]any
	expect(t, tool.do("POST", "/api/v3/tag", map[string]any{"label": "4K"}, &tag), http.StatusCreated)
	movie["tags"] = []any{tag["id"]}
	movie["monitored"] = false
	expect(t, tool.do("PUT", "/api/v3/movie/"+jsonNum(movie["id"].(float64)), movie, &movie), http.StatusAccepted)
	if movie["monitored"] != false || len(movie["tags"].([]any)) != 1 {
		t.Fatalf("updated movie = %v", movie)
	}

	// A command runs a real search job; queue and history follow.
	movie["monitored"] = true
	expect(t, tool.do("PUT", "/api/v3/movie/"+jsonNum(movie["id"].(float64)), movie, nil), http.StatusAccepted)
	var cmd map[string]any
	expect(t, tool.do("POST", "/api/v3/command", map[string]any{"name": "MoviesSearch", "movieIds": []any{movie["id"]}}, &cmd), http.StatusCreated)
	contract(t, "command", cmd)
	waitFor(t, "the command to finish", 10*time.Second, func() bool {
		tool.do("GET", "/api/v3/command/"+jsonNum(cmd["id"].(float64)), nil, &cmd)
		return cmd["status"] == "completed"
	})
	var hist map[string]any
	waitFor(t, "history", 10*time.Second, func() bool {
		tool.do("GET", "/api/v3/history?page=1&pageSize=10", nil, &hist)
		return hist["totalRecords"].(float64) >= 1
	})
	contract(t, "history_page", hist)
	rec := hist["records"].([]any)[len(hist["records"].([]any))-1].(map[string]any)
	if rec["eventType"] != "grabbed" {
		t.Fatalf("history record = %v", rec)
	}
	var queue map[string]any
	expect(t, tool.do("GET", "/api/v3/queue", nil, &queue), http.StatusOK)
	contract(t, "queue_page", queue)
	var cal []map[string]any
	expect(t, tool.do("GET", "/api/v3/calendar?start=2024-01-01&end=2024-12-31", nil, &cal), http.StatusOK)
	if len(cal) != 1 || cal[0]["title"] != "Northlight" {
		t.Fatalf("calendar = %v", cal)
	}
	var files []map[string]any
	expect(t, tool.do("GET", "/api/v3/moviefile?movieId="+jsonNum(movie["id"].(float64)), nil, &files), http.StatusOK)
	// Unknown endpoints say so in Radarr's error shape.
	var e map[string]any
	// (/api/v3/series is Sonarr's since phase 4; artists are Lidarr's, not here.)
	expect(t, tool.do("GET", "/api/v3/artist", nil, &e), http.StatusNotFound)
	if e["message"] == nil {
		t.Fatalf("error = %v", e)
	}
	// Members can read but not change things.
	expect(t, tool.do("DELETE", "/api/v3/moviefile/1", nil, nil), http.StatusMethodNotAllowed)
}
