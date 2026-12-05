package tmdb

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLiveTMDB talks to the real TMDB with the owner's key. It only runs
// when STAYARR_TMDB_LIVE_KEY_FILE names a file holding the key (e.g.
// .dev/tmdb.key); the key is never logged.
func TestLiveTMDB(t *testing.T) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := c.Check(ctx); err != nil {
		t.Fatalf("TMDB check: %v", err)
	}
	// TMDB's own documentation example id.
	m, err := c.Movie(ctx, 550)
	if err != nil {
		t.Fatalf("movie lookup: %v", err)
	}
	d := m.Dates("GB")
	if m.Title == "" || m.Runtime == 0 || m.IMDbID == "" || d.Cinema == "" {
		t.Fatalf("movie 550 looks incomplete: title=%q runtime=%d imdb=%q dates=%+v", m.Title, m.Runtime, m.IMDbID, d)
	}
	res, err := c.Search(ctx, m.Title, m.Year())
	if err != nil || len(res) == 0 {
		t.Fatalf("search by title: %v (%d results)", err, len(res))
	}
	found, err := c.FindByIMDb(ctx, m.IMDbID)
	if err != nil || len(found) == 0 || found[0].ID != 550 {
		t.Fatalf("find by IMDb id: %v %+v", err, found)
	}
	t.Logf("live TMDB ok: id 550, %d min, %d alt titles, cinema %s, digital %s, cert %q, search %d results",
		m.Runtime, len(m.AltTitles()), d.Cinema, d.Digital, d.Certification, len(res))
}
