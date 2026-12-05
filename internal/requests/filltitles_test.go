package requests

import (
	"context"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Field notes item 134, R10-5: Seerr requests saved since v0.3.3 as
// "Unknown title (TMDB n)" were never filled in: FillTitles looked only
// for the older "TMDB n".
func TestFillTitlesFillsBothPlaceholders(t *testing.T) {
	ctx := context.Background()
	s, _ := requestWorld(t, "pending", false)
	fake := testfakes.NewTMDB("tmdb-key-r10")
	defer fake.Close()
	c := tmdb.New(func(context.Context) string { return "tmdb-key-r10" }, nil)
	c.BaseURL = fake.URL
	s.TMDB = c
	s.Users = &users.Service{DB: s.DB, Clock: s.Clock, Log: s.Log}
	for _, q := range []string{
		`INSERT INTO requests (id, user_id, kind, tmdb_id, title, status, source, created_at, updated_at) VALUES (2, 1, 'film', 812013, 'Unknown title (TMDB 812013)', 'pending', 'seerr', 1, 1)`,
		`INSERT INTO requests (id, user_id, kind, tmdb_id, title, status, source, created_at, updated_at) VALUES (3, 1, 'film', 812012, 'TMDB 812012', 'pending', 'seerr', 1, 1)`,
	} {
		if _, err := s.DB.SQL.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.FillTitles(ctx, 50); n != 2 {
		t.Errorf("filled %d, want 2", n)
	}
	for id, placeholder := range map[int64]string{2: "Unknown title (TMDB 812013)", 3: "TMDB 812012"} {
		if r, _ := s.DB.Q.GetRequest(ctx, id); r.Title == "" || r.Title == placeholder {
			t.Errorf("request %d still reads %q", id, r.Title)
		}
	}
}
