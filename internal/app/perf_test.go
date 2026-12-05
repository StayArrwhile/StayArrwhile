package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// seedFilms inserts n films (a third with files, some downloading) in one
// transaction, straight into the database.
func seedFilms(t *testing.T, h *harness, n int) {
	t.Helper()
	ctx := context.Background()
	db := h.app.DB.SQL
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var root int64
	if err := tx.QueryRowContext(ctx, "SELECT id FROM root_folders WHERE kind = 'film'").Scan(&root); err != nil {
		t.Fatal(err)
	}
	words := []string{"Harbour", "Copper", "Kestrel", "Glass", "Quiet", "Moon", "Wren", "Fathom", "North", "Light", "Signal", "Tide", "Static", "Road", "Season", "Thunder"}
	now := time.Now().UnixMilli()
	for i := 0; i < n; i++ {
		title := fmt.Sprintf("%s %s %d", words[i%len(words)], words[(i/len(words))%len(words)], i)
		genres := []string{"Drama", "Thriller", "Comedy", "Science Fiction", "Documentary"}
		res, err := tx.ExecContext(ctx, `INSERT INTO films (tmdb_id, title, sort_title, clean_title, year, profile_id, root_folder_id, path,
			added_at, available_at, poster_path, runtime, rating, genres_json) VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, 0, ?, 100, 6.5, ?)`,
			900000+i, title, strings.ToLower(title), strings.ToLower(strings.ReplaceAll(title, " ", "")), 1990+i%36, root,
			fmt.Sprintf("/media/films/%s", title), now-int64(i)*1000, fmt.Sprintf("/p%d.jpg", i),
			fmt.Sprintf(`["%s","%s"]`, genres[i%5], genres[(i+2)%5]))
		if err != nil {
			t.Fatal(err)
		}
		if i%3 == 0 {
			id, _ := res.LastInsertId()
			fr, err := tx.ExecContext(ctx, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('film', ?, ?, ?, 7, ?)`,
				id, fmt.Sprintf("/media/films/%s/f.mkv", title), int64(8+i%20)<<30, now)
			if err != nil {
				t.Fatal(err)
			}
			fid, _ := fr.LastInsertId()
			if _, err := tx.ExecContext(ctx, "UPDATE films SET file_id = ? WHERE id = ?", fid, id); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// TestTenThousandFilms checks the Films grid's API stays fast with 10k
// films: the first page answers in under 300 ms (checklist), and so do the
// filtered and sorted variants.
func TestTenThousandFilms(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 10,000 films")
	}
	w := newFilmWorld(t, nil, nil)
	n := 10_000 / raceShrink
	seedFilms(t, w.h, n)
	limit := budget(300 * time.Millisecond) // asserted in CI's budgets stage only (budgets_test.go)
	for _, q := range []string{
		"?sort=added&limit=120",
		"?sort=title&limit=120",
		"?sort=size&limit=120",
		"?state=ondisk&sort=added&limit=120",
		"?state=wanted&sort=year&limit=120",
		"?search=harbour&limit=120",
		"?genre=Documentary&sort=title&limit=120",
		"?qualityId=7&sort=size&limit=120",
		fmt.Sprintf("?sort=added&limit=120&offset=%d", n-200),
	} {
		// Warm once (statement cache), then time the next call.
		w.c.do("GET", "/api/v1/films"+q, nil, nil)
		start := time.Now()
		var page struct {
			Items  []map[string]any
			Total  int
			Counts map[string]int
		}
		expect(t, w.c.do("GET", "/api/v1/films"+q, nil, &page), http.StatusOK)
		took := time.Since(start)
		t.Logf("GET /films%s → %d of %d in %s", q, len(page.Items), page.Total, took.Round(time.Millisecond))
		overBudget(t, took, limit, "GET /films%s", q)
		if len(page.Items) == 0 {
			t.Errorf("GET /films%s returned nothing", q)
		}
	}
	var genres []struct {
		Name  string
		Count int
	}
	expect(t, w.c.do("GET", "/api/v1/films/genres", nil, &genres), http.StatusOK)
	if len(genres) != 5 || genres[0].Count != n*2/5 {
		t.Errorf("genres = %+v", genres)
	}
}
