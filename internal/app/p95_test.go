package app_test

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"
)

// seedMixed adds a mixed library on top of seedFilms: series with seasons
// and episodes (a third on disk), artists with albums, history and
// requests, all in one transaction straight into the database.
func seedMixed(t *testing.T, h *harness, series, epsPerSeries, artists, albumsPerArtist int) {
	t.Helper()
	ctx := context.Background()
	tx, err := h.app.DB.SQL.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) int64 {
		res, err := tx.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q[:min(len(q), 60)], err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	var tvRoot, musicRoot, metaProfile int64
	_ = tx.QueryRowContext(ctx, "SELECT id FROM root_folders WHERE kind = 'tv'").Scan(&tvRoot)
	_ = tx.QueryRowContext(ctx, "SELECT id FROM root_folders WHERE kind = 'music'").Scan(&musicRoot)
	_ = tx.QueryRowContext(ctx, "SELECT id FROM metadata_profiles ORDER BY id LIMIT 1").Scan(&metaProfile)
	now := time.Now()
	words := []string{"Undertow", "Paper", "Planets", "Saltwater", "Kings", "Signal", "Fires", "Low", "Orbit", "Eleven", "Bells", "Harbour"}
	for i := 0; i < series; i++ {
		title := fmt.Sprintf("%s %s %d", words[i%len(words)], words[(i/len(words))%len(words)], i)
		sid := exec(`INSERT INTO series (tmdb_id, title, sort_title, clean_title, year, profile_id, root_folder_id, path, added_at, tmdb_status, poster_path)
			VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, 'Returning Series', ?)`,
			700000+i, title, strings.ToLower(title), strings.ToLower(strings.ReplaceAll(title, " ", "")), 2000+i%26, tvRoot,
			"/media/tv/"+title, now.Add(-time.Duration(i)*time.Minute).UnixMilli(), fmt.Sprintf("/s%d.jpg", i))
		seasons := 2
		for sn := 1; sn <= seasons; sn++ {
			exec("INSERT INTO seasons (series_id, number, monitored) VALUES (?, ?, 1)", sid, sn)
		}
		for e := 0; e < epsPerSeries; e++ {
			sn, en := 1+e/(epsPerSeries/seasons), 1+e%(epsPerSeries/seasons)
			air := now.Add(time.Duration(e-epsPerSeries+3)*7*24*time.Hour + time.Duration(i%50)*time.Hour)
			eid := exec(`INSERT INTO episodes (series_id, season_number, episode_number, title, air_date_utc, air_date, monitored)
				VALUES (?, ?, ?, ?, ?, ?, 1)`, sid, sn, en, fmt.Sprintf("Episode %d", en), air.UnixMilli(), air.Format("2006-01-02"))
			if (i+e)%3 == 0 && air.Before(now) {
				fid := exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('episode', ?, ?, ?, 7, ?)`,
					sid, fmt.Sprintf("/media/tv/%s/S%02dE%02d.mkv", title, sn, en), int64(1+e%3)<<30, now.UnixMilli())
				exec("UPDATE episodes SET file_id = ? WHERE id = ?", fid, eid)
			}
		}
	}
	for i := 0; i < artists; i++ {
		name := fmt.Sprintf("The %s %s %d", words[(i+3)%len(words)], words[(i/7)%len(words)], i)
		aid := exec(`INSERT INTO artists (mbid, name, sort_name, clean_name, profile_id, metadata_profile_id, root_folder_id, path, added_at, monitored)
			VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?, 1)`,
			fmt.Sprintf("00000000-0000-4000-8000-%012d", i), name, strings.ToLower(name), strings.ToLower(strings.ReplaceAll(name, " ", "")),
			metaProfile, musicRoot, "/media/music/"+name, now.Add(-time.Duration(i)*time.Minute).UnixMilli())
		for a := 0; a < albumsPerArtist; a++ {
			rel := now.AddDate(0, 0, (a-albumsPerArtist+1)*60+i%20)
			exec(`INSERT INTO albums (artist_id, mbid, title, clean_title, primary_type, release_date, release_at, year, monitored, added_at)
				VALUES (?, ?, ?, ?, 'Album', ?, ?, ?, 1, ?)`, aid, fmt.Sprintf("10000000-0000-4000-8000-%06d%06d", i, a),
				fmt.Sprintf("Album %d", a+1), fmt.Sprintf("album%d", a+1), rel.Format("2006-01-02"), rel.UnixMilli(), rel.Year(), now.UnixMilli())
		}
	}
	for i := 0; i < 3000; i++ {
		exec(`INSERT INTO history (at, item_kind, item_id, event, source_title, quality_id) VALUES (?, 'film', ?, ?, ?, 7)`,
			now.Add(-time.Duration(i)*time.Minute).UnixMilli(), 1+i%5000, []string{"grabbed", "imported"}[i%2], fmt.Sprintf("Release.%d.1080p.WEB-DL", i))
	}
	var owner int64
	_ = tx.QueryRowContext(ctx, "SELECT id FROM users WHERE role = 'owner'").Scan(&owner)
	for i := 0; i < 200; i++ {
		at := now.Add(-time.Duration(i) * time.Hour).UnixMilli()
		exec(`INSERT INTO requests (user_id, kind, tmdb_id, title, status, created_at, updated_at) VALUES (?, 'film', ?, ?, ?, ?, ?)`,
			owner, 950000+i, fmt.Sprintf("Requested %d", i), []string{"pending", "approved", "available"}[i%3], at, at)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func p95(ds []time.Duration) time.Duration {
	s := append([]time.Duration{}, ds...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s[int(math.Ceil(0.95*float64(len(s))))-1]
}

// TestTenThousandItemsP95 is phase 9's performance item: with a 10k-item
// library (7,000 films, 2,000 series with 20,000 episodes, 1,000 artists
// with 5,000 albums, plus history and requests) every hot API answers with
// a 95th percentile under 150 ms.
func TestTenThousandItemsP95(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a 10,000-item library")
	}
	w := newFilmWorld(t, nil, nil)
	// A tenth of it under the race detector (raceShrink).
	nSeries, nArtists := 2000/raceShrink, 1000/raceShrink
	seedFilms(t, w.h, 7000/raceShrink)
	seedMixed(t, w.h, nSeries, 10, nArtists, 5)
	// Let the start-up jobs get going so the first of them don't share the
	// timing. Not "wait until no job is running": on a library this size the
	// start-up searches run for minutes (longer under the race detector,
	// where the budgets aren't asserted), and the APIs are measured while
	// they do, as on a real install.
	time.Sleep(500 * time.Millisecond)
	limit := budget(150 * time.Millisecond) // asserted in CI's budgets stage only (budgets_test.go)
	var series struct{ Items []struct{ ID int64 } }
	expect(t, w.c.do("GET", "/api/v1/series", nil, &series), http.StatusOK)
	var artists []struct{ ID int64 }
	expect(t, w.c.do("GET", "/api/v1/music/artists", nil, &artists), http.StatusOK)
	if len(series.Items) != nSeries || len(artists) != nArtists {
		t.Fatalf("seeded %d series, %d artists", len(series.Items), len(artists))
	}
	sid, aid := series.Items[nSeries/2].ID, artists[nArtists/2].ID
	fid := 2500 / raceShrink
	// v0.3.2: a title's page (a library film; TMDB doesn't know the seeded
	// ids, so this is the page on the library's own facts), its history and
	// what "Add with…" offers.
	var film struct {
		TMDbID int64 `json:"tmdbId"`
	}
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", fid), nil, &film), http.StatusOK)
	paths := []string{
		fmt.Sprintf("/api/v1/titles/film/%d", film.TMDbID),
		fmt.Sprintf("/api/v1/films/%d/history", fid),
		"/api/v1/requests/add-options?kind=film",
		"/api/v1/films?sort=added&limit=120",
		fmt.Sprintf("/api/v1/films?sort=title&limit=120&offset=%d", 3600/raceShrink),
		"/api/v1/films?state=wanted&sort=year&limit=120",
		"/api/v1/films?search=harbour&limit=120",
		fmt.Sprintf("/api/v1/films/%d", fid),
		"/api/v1/series",
		fmt.Sprintf("/api/v1/series/%d", sid),
		fmt.Sprintf("/api/v1/series/%d/episodes", sid),
		"/api/v1/music/artists",
		fmt.Sprintf("/api/v1/music/artists/%d", aid),
		"/api/v1/overview",
		// v0.3.0: the rows pages and the household's Home.
		"/api/v1/library/rows?kind=film",
		"/api/v1/library/rows?kind=series",
		"/api/v1/library/rows?kind=music",
		"/api/v1/home",
		"/api/v1/forecast",
		"/api/v1/search?q=harbour",
		"/api/v1/queue",
		"/api/v1/history?limit=50",
		"/api/v1/requests",
		"/api/v1/system/summary",
		"/api/v1/system/status",
		"/api/v1/system/health",
		"/api/v1/system/file-facts", // v0.3.2: counts every film and episode file
		"/api/v1/profiles",
		"/api/v1/indexers",
	}
	const runs = 30
	var worst time.Duration
	var all []time.Duration
	for _, p := range paths {
		for i := 0; i < 2; i++ { // warm the statement cache
			w.c.do("GET", p, nil, nil)
		}
		var ds []time.Duration
		for i := 0; i < runs; i++ {
			start := time.Now()
			resp := w.c.do("GET", p, nil, nil)
			ds = append(ds, time.Since(start))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s = %d", p, resp.StatusCode)
			}
		}
		v := p95(ds)
		all = append(all, ds...)
		worst = max(worst, v)
		t.Logf("p95 %-52s %6.1f ms", p, float64(v.Microseconds())/1000)
		overBudget(t, v, limit, "GET %s: p95", p)
	}
	t.Logf("p95 over all %d requests: %.1f ms (worst endpoint %.1f ms)", len(all), float64(p95(all).Microseconds())/1000, float64(worst.Microseconds())/1000)
}
