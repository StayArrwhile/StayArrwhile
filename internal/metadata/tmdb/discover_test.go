package tmdb_test

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// memCache is a tmdb.Cache in memory.
type memCache struct {
	mu sync.Mutex
	m  map[string][]byte
}

func (c *memCache) Get(_ context.Context, key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.m[key]
	return b, ok
}

func (c *memCache) Put(_ context.Context, key string, value []byte, _ time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[key] = value
}

func newClient(t *testing.T) (*tmdb.Client, *testfakes.TMDB) {
	t.Helper()
	f := testfakes.NewTMDB("list-key")
	t.Cleanup(f.Close)
	c := tmdb.New(func(context.Context) string { return "list-key" }, &memCache{m: map[string][]byte{}})
	c.BaseURL = f.URL + "/3"
	c.Region = func(context.Context) string { return "GB" }
	return c, f
}

func TestDiscoverLists(t *testing.T) {
	c, f := newClient(t)
	ctx := context.Background()

	tr, err := c.Trending(ctx, "all", 1)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, it := range tr.Results {
		kinds[it.Kind("")]++
		if it.DisplayTitle() == "" || it.PosterPath == "" || it.Year() == 0 {
			t.Errorf("incomplete item %+v", it)
		}
	}
	if kinds["film"] == 0 || kinds["series"] == 0 || tr.TotalPages < 1 || len(tr.Results) > 20 {
		t.Fatalf("trending kinds %v, %d pages, %d results", kinds, tr.TotalPages, len(tr.Results))
	}
	// Page 2 of the mixed list exists (the fixture has more than 20 titles).
	if tr.TotalPages < 2 {
		t.Fatalf("trending has %d pages", tr.TotalPages)
	}
	p2, err := c.Trending(ctx, "all", 2)
	if err != nil || len(p2.Results) == 0 || p2.Page != 2 {
		t.Fatalf("page 2: %v %+v", err, p2)
	}

	// Cached: the same call again costs nothing.
	before := f.CallCount()
	if _, err := c.Trending(ctx, "all", 1); err != nil {
		t.Fatal(err)
	}
	if f.CallCount() != before {
		t.Fatalf("a cached list called TMDB again (%d → %d)", before, f.CallCount())
	}

	for _, list := range []string{"popular", "now_playing", "upcoming"} {
		p, err := c.MovieList(ctx, list, 1)
		if err != nil || len(p.Results) == 0 {
			t.Fatalf("%s: %v (%d)", list, err, len(p.Results))
		}
		for _, it := range p.Results {
			if it.Kind("film") != "film" {
				t.Fatalf("%s: %+v", list, it)
			}
		}
	}
	up, _ := c.MovieList(ctx, "upcoming", 1)
	if len(up.Results) != 1 || up.Results[0].Title != "Fathom" {
		t.Fatalf("upcoming %+v", up.Results)
	}
	for _, list := range []string{"popular", "on_the_air"} {
		p, err := c.TVList(ctx, list, 1)
		if err != nil || len(p.Results) == 0 || p.Results[0].Kind("series") != "series" || p.Results[0].Name == "" {
			t.Fatalf("%s: %v %+v", list, err, p)
		}
	}
	fam, err := c.DiscoverMovies(ctx, tmdb.DiscoverQuery{Genre: 10751}, 1)
	if err != nil || len(fam.Results) == 0 {
		t.Fatalf("family films: %v", err)
	}
	for _, it := range fam.Results {
		if !hasGenre(it.GenreIDs, 10751) {
			t.Fatalf("not a family film: %+v", it)
		}
	}
	dig, err := c.DiscoverMovies(ctx, tmdb.DiscoverQuery{Digital: true, From: "2026-10-01", To: "2026-11-30"}, 1)
	if err != nil || len(dig.Results) == 0 {
		t.Fatalf("digital: %v", err)
	}
	if _, err := c.DiscoverTV(ctx, tmdb.DiscoverQuery{Digital: true}, 1); err == nil {
		t.Fatal("series have no digital release type")
	}
	kids, err := c.DiscoverTV(ctx, tmdb.DiscoverQuery{Genre: 10762}, 1)
	if err != nil || len(kids.Results) != 1 || kids.Results[0].Name != "Paper Boats" {
		t.Fatalf("kids series: %v %+v", err, kids.Results)
	}

	gs, err := c.Genres(ctx, "movie")
	if err != nil || len(gs) != 19 || gs[0].ID != 28 || gs[0].Name != "Action" {
		t.Fatalf("film genres %v %+v", err, gs)
	}
	tg, err := c.Genres(ctx, "tv")
	if err != nil || len(tg) != 16 {
		t.Fatalf("series genres %v %d", err, len(tg))
	}

	cr, err := c.Credits(ctx, "movie", 812011)
	if err != nil || len(cr.Cast) == 0 || cr.Cast[0].Name == "" || cr.Cast[0].Character == "" || cr.Cast[0].ProfilePath == "" {
		t.Fatalf("credits %v %+v", err, cr)
	}
	if _, err := c.Credits(ctx, "movie", 1); err != tmdb.ErrNotFound {
		t.Fatalf("unknown film's credits: %v", err)
	}
	rec, err := c.Recommendations(ctx, "movie", 812011, 1)
	if err != nil || len(rec.Results) == 0 {
		t.Fatalf("recommendations %v", err)
	}
	for _, it := range rec.Results {
		if it.ID == 812011 || it.Kind("") != "film" {
			t.Fatalf("recommendation %+v", it)
		}
	}
	trec, err := c.Recommendations(ctx, "tv", 91001, 1)
	if err != nil || len(trec.Results) == 0 || trec.Results[0].Kind("") != "series" {
		t.Fatalf("series recommendations %v %+v", err, trec)
	}
}

func TestDiscoverListsRefuseNonsense(t *testing.T) {
	c, f := newClient(t)
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"page 0":         func() error { _, err := c.Trending(ctx, "all", 0); return err },
		"page 501":       func() error { _, err := c.MovieList(ctx, "popular", 501); return err },
		"media":          func() error { _, err := c.Trending(ctx, "person", 1); return err },
		"film list":      func() error { _, err := c.MovieList(ctx, "latest", 1); return err },
		"series list":    func() error { _, err := c.TVList(ctx, "../movie", 1); return err },
		"genres":         func() error { _, err := c.Genres(ctx, "music"); return err },
		"credits":        func() error { _, err := c.Credits(ctx, "person", 1); return err },
		"recommendation": func() error { _, err := c.Recommendations(ctx, "collection", 1, 1); return err },
	} {
		if err := call(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if f.CallCount() != 0 {
		t.Fatalf("nonsense reached TMDB %d times", f.CallCount())
	}
}

func TestDiscoverListsNoKeyAndOutage(t *testing.T) {
	c, f := newClient(t)
	ctx := context.Background()
	c.Key = func(context.Context) string { return "" }
	if _, err := c.Trending(ctx, "all", 1); err != tmdb.ErrNoKey {
		t.Fatalf("no key: %v", err)
	}
	c.Key = func(context.Context) string { return "list-key" }
	f.SetFailWith(http.StatusServiceUnavailable)
	c.HTTP.Timeout = 5 * time.Second
	_, err := c.TVList(ctx, "popular", 1)
	if err == nil {
		t.Fatal("an outage gave no error")
	}
	if containsKey(err.Error(), "list-key") {
		t.Fatalf("the error shows the key: %v", err)
	}
}

func hasGenre(ids []int, id int) bool {
	for _, g := range ids {
		if g == id {
			return true
		}
	}
	return false
}

func containsKey(s, key string) bool {
	for i := 0; i+len(key) <= len(s); i++ {
		if s[i:i+len(key)] == key {
			return true
		}
	}
	return false
}
