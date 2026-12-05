package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestBannerShowsTheLatestImports is F1: the banner on Films shows the
// latest imports over their backdrops, newest first, one slide per film,
// with what Play and the slide's line need.
func TestBannerShowsTheLatestImports(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases[:1], nil)
	var slides []map[string]any
	expect(t, w.c.do("GET", "/api/v1/banner?kind=film", nil, &slides), http.StatusOK)
	if len(slides) != 0 {
		t.Fatalf("an empty library has no slides: %v", slides)
	}
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	// Added, not imported yet: it fills the banner as "new in the library".
	expect(t, w.c.do("GET", "/api/v1/banner?kind=film", nil, &slides), http.StatusOK)
	if len(slides) != 1 || slides[0]["reason"] != "added" || slides[0]["playable"] != false {
		t.Fatalf("slides before the import = %v", slides)
	}
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)
	waitFor(t, "the import", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	expect(t, w.c.do("GET", "/api/v1/banner?kind=film", nil, &slides), http.StatusOK)
	if len(slides) != 1 {
		t.Fatalf("slides = %v", slides)
	}
	s := slides[0]
	if s["title"] != "Northlight" || s["subtitle"] != "2024" || s["reason"] != "imported" || s["quality"] != "Bluray-1080p" ||
		s["playable"] != true || !strings.HasPrefix(s["backdropPath"].(string), "/b") || s["href"] != "/films/"+id {
		t.Fatalf("slide = %v", s)
	}
	expect(t, w.c.do("GET", "/api/v1/banner?kind=series", nil, &slides), http.StatusOK)
	if len(slides) != 0 {
		t.Fatalf("series slides = %v", slides)
	}
}
