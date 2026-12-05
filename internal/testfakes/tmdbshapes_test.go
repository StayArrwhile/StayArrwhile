package testfakes

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
)

func loadTMDBShapes(t *testing.T) map[string][]string {
	t.Helper()
	b, err := os.ReadFile("../../testdata/tmdb/tmdb-shapes.json")
	if err != nil {
		t.Fatal(err)
	}
	raw := map[string]json.RawMessage{}
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for k, v := range raw {
		if strings.HasPrefix(k, "_") {
			continue
		}
		var fields []string
		if err := json.Unmarshal(v, &fields); err != nil {
			t.Fatalf("%s: %v", k, err)
		}
		out[k] = fields
	}
	return out
}

// TestTMDBFakeMatchesRecordedShapes keeps the TMDB fake honest for
// Discover (F2): every field TMDB's own answers carry is in the fake's.
func TestTMDBFakeMatchesRecordedShapes(t *testing.T) {
	f := NewTMDB("shape-key")
	defer f.Close()
	shapes := loadTMDBShapes(t)
	get := func(path string) any {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		return getJSON(t, http.MethodGet, f.URL+"/3"+path+sep+"api_key=shape-key", nil, nil)
	}
	byType := func(v any, typ string) any {
		for _, it := range field(v, "results").([]any) {
			if field(it, "media_type") == typ {
				return it
			}
		}
		t.Fatalf("no %s in %v", typ, v)
		return nil
	}
	trending := get("/trending/all/week")
	has(t, "trending", trending, shapes["GET /trending/all/week"])
	has(t, "trending film", byType(trending, "movie"), shapes["GET /trending/all/week results[] movie"])
	has(t, "trending series", byType(trending, "tv"), shapes["GET /trending/all/week results[] tv"])
	popular := get("/movie/popular")
	has(t, "popular", popular, shapes["GET /movie/popular"])
	has(t, "popular film", first(field(popular, "results")), shapes["GET /movie/popular results[]"])
	has(t, "now playing", get("/movie/now_playing?region=GB"), shapes["GET /movie/now_playing"])
	has(t, "upcoming", get("/movie/upcoming?region=GB"), shapes["GET /movie/upcoming"])
	has(t, "popular series", first(field(get("/tv/popular"), "results")), shapes["GET /tv/popular results[]"])
	has(t, "on the air", get("/tv/on_the_air"), shapes["GET /tv/on_the_air"])
	has(t, "discover films", get("/discover/movie?with_genres=35"), shapes["GET /discover/movie"])
	has(t, "discover series", get("/discover/tv?with_genres=18"), shapes["GET /discover/tv"])
	has(t, "film genre", first(field(get("/genre/movie/list"), "genres")), shapes["GET /genre/movie/list genres[]"])
	has(t, "series genre", first(field(get("/genre/tv/list"), "genres")), shapes["GET /genre/tv/list genres[]"])
	credits := get("/movie/812011/credits")
	has(t, "film credits", credits, shapes["GET /movie/{id}/credits"])
	has(t, "film cast", first(field(credits, "cast")), shapes["GET /movie/{id}/credits cast[]"])
	has(t, "series cast", first(field(get("/tv/91011/credits"), "cast")), shapes["GET /tv/{id}/credits cast[]"])
	has(t, "film recommendation", first(field(get("/movie/812011/recommendations"), "results")), shapes["GET /movie/{id}/recommendations results[]"])
	has(t, "series recommendation", first(field(get("/tv/91001/recommendations"), "results")), shapes["GET /tv/{id}/recommendations results[]"])
	has(t, "film genres", first(field(get("/movie/812011"), "genres")), shapes["GET /movie/{id} genres[]"])

	// Genre filters and release windows narrow the lists.
	family := field(get("/discover/movie?with_genres=10751"), "results").([]any)
	for _, it := range family {
		if field(it, "title") == "Northlight" {
			t.Fatal("Northlight is not a family film")
		}
	}
	if len(family) == 0 {
		t.Fatal("no family films")
	}
	digital := field(get("/discover/movie?with_release_type=4&release_date.gte=2026-10-01&release_date.lte=2026-11-30"), "results").([]any)
	if len(digital) == 0 || len(digital) >= len(Films) {
		t.Fatalf("%d films on digital in the window", len(digital))
	}
}
