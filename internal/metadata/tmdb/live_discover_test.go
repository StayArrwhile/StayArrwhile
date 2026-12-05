package tmdb

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveTMDBDiscover checks Discover's endpoints (F2) on the real TMDB
// against the recorded shapes in testdata/tmdb/tmdb-shapes.json. Like
// TestLiveTMDB it only runs when STAYARR_TMDB_LIVE_KEY_FILE names a file
// holding the owner's key, and only with the owner's OK. About 14 calls.
func TestLiveTMDBDiscover(t *testing.T) {
	path := os.Getenv("STAYARR_TMDB_LIVE_KEY_FILE")
	if path == "" {
		t.Skip("set STAYARR_TMDB_LIVE_KEY_FILE to run against the real TMDB")
	}
	b, err := os.ReadFile(path) //nolint:gosec // developer-supplied path
	if err != nil {
		t.Fatal(err)
	}
	key := strings.TrimSpace(string(b))
	c := New(func(context.Context) string { return key }, nil)
	c.Language = func(context.Context) string { return "en-GB" }
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	raw, err := os.ReadFile("../../../testdata/tmdb/tmdb-shapes.json")
	if err != nil {
		t.Fatal(err)
	}
	shapes := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &shapes); err != nil {
		t.Fatal(err)
	}
	fields := func(k string) []string {
		var f []string
		if err := json.Unmarshal(shapes[k], &f); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		return f
	}
	get := func(p string, q url.Values) map[string]any {
		t.Helper()
		var out map[string]any
		if err := c.get(ctx, p, q, 0, &out); err != nil {
			t.Fatalf("GET %s: %v", p, err)
		}
		return out
	}
	has := func(what string, v any, k string) {
		t.Helper()
		m, ok := v.(map[string]any)
		if !ok {
			t.Fatalf("%s: not an object", what)
		}
		for _, f := range fields(k) {
			if _, ok := m[f]; !ok {
				t.Errorf("%s: TMDB's answer has no %q (shape %q)", what, f, k)
			}
		}
	}
	firstOf := func(v map[string]any, list, mediaType string) any {
		arr, _ := v[list].([]any)
		for _, it := range arr {
			if m, ok := it.(map[string]any); ok && (mediaType == "" || m["media_type"] == mediaType) {
				return it
			}
		}
		t.Fatalf("no %s %s", list, mediaType)
		return nil
	}
	gb := url.Values{"region": {"GB"}}

	tr := get("/trending/all/week", nil)
	has("trending", tr, "GET /trending/all/week")
	has("trending film", firstOf(tr, "results", "movie"), "GET /trending/all/week results[] movie")
	has("trending series", firstOf(tr, "results", "tv"), "GET /trending/all/week results[] tv")
	pop := get("/movie/popular", nil)
	has("popular", pop, "GET /movie/popular")
	has("popular film", firstOf(pop, "results", ""), "GET /movie/popular results[]")
	has("now playing", get("/movie/now_playing", gb), "GET /movie/now_playing")
	has("upcoming", get("/movie/upcoming", gb), "GET /movie/upcoming")
	has("popular series", firstOf(get("/tv/popular", nil), "results", ""), "GET /tv/popular results[]")
	has("on the air", get("/tv/on_the_air", nil), "GET /tv/on_the_air")
	has("discover films", get("/discover/movie", url.Values{"with_genres": {"35"}, "include_adult": {"false"}}), "GET /discover/movie")
	has("discover series", get("/discover/tv", url.Values{"with_genres": {"18"}, "include_adult": {"false"}}), "GET /discover/tv")
	has("film genre", firstOf(get("/genre/movie/list", nil), "genres", ""), "GET /genre/movie/list genres[]")
	has("series genre", firstOf(get("/genre/tv/list", nil), "genres", ""), "GET /genre/tv/list genres[]")
	// TMDB's own documentation examples: film 550, series 1399.
	cr := get("/movie/550/credits", nil)
	has("film credits", cr, "GET /movie/{id}/credits")
	has("film cast", firstOf(cr, "cast", ""), "GET /movie/{id}/credits cast[]")
	has("series cast", firstOf(get("/tv/1399/credits", nil), "cast", ""), "GET /tv/{id}/credits cast[]")
	has("film recommendation", firstOf(get("/movie/550/recommendations", nil), "results", ""), "GET /movie/{id}/recommendations results[]")
	has("series recommendation", firstOf(get("/tv/1399/recommendations", nil), "results", ""), "GET /tv/{id}/recommendations results[]")

	// And the typed client reads them.
	p, err := c.Trending(ctx, "all", 1)
	if err != nil || len(p.Results) == 0 || p.TotalPages < 2 {
		t.Fatalf("typed trending: %v (%d results, %d pages)", err, len(p.Results), p.TotalPages)
	}
	t.Logf("live TMDB Discover ok: %d trending results on page 1 of %d", len(p.Results), p.TotalPages)
}
