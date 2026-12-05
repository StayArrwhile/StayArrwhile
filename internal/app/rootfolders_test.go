package app_test

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRootFoldersAllKinds is field-notes item 20: a TV or Music root used
// to show "0 series · 0 B" and "0 artists · 0 B", and could be removed
// while series or albums still lived in it, because only films were
// counted. Each kind now counts its items and sizes, and no root that
// holds anything can be removed.
func TestRootFoldersAllKinds(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	ctx := context.Background()
	base := t.TempDir()
	add := func(kind, name string) int64 {
		var rf map[string]any
		expect(t, c.do("POST", "/api/v1/root-folders", map[string]any{"path": filepath.ToSlash(filepath.Join(base, name)), "kind": kind, "createMissing": true}, &rf), http.StatusCreated)
		return int64(rf["id"].(float64))
	}
	filmRoot, tvRoot, musicRoot := add("film", "Movies"), add("tv", "TV"), add("music", "Music")
	emptyTV := add("tv", "TV2")
	exec := func(q string, args ...any) int64 {
		res, err := h.app.DB.SQL.ExecContext(ctx, q, args...)
		if err != nil {
			t.Fatalf("%s: %v", q[:min(len(q), 60)], err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	now := time.Now().UnixMilli()
	var profile, meta int64
	_ = h.app.DB.SQL.QueryRowContext(ctx, "SELECT id FROM quality_profiles ORDER BY id LIMIT 1").Scan(&profile)
	_ = h.app.DB.SQL.QueryRowContext(ctx, "SELECT id FROM metadata_profiles ORDER BY id LIMIT 1").Scan(&meta)

	// A film with a 3 GiB file.
	fid := exec(`INSERT INTO films (tmdb_id, title, sort_title, clean_title, year, profile_id, root_folder_id, path, added_at)
		VALUES (1, 'Northlight', 'northlight', 'northlight', 2024, ?, ?, '/m/Northlight (2024)', ?)`, profile, filmRoot, now)
	mf := exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('film', ?, '/m/Northlight (2024)/n.mkv', ?, 7, ?)`, fid, int64(3)<<30, now)
	exec("UPDATE films SET file_id = ? WHERE id = ?", mf, fid)

	// A series with three episodes: two files of 1 GiB, one a double
	// episode that shares its file.
	sid := exec(`INSERT INTO series (tmdb_id, title, sort_title, clean_title, year, profile_id, root_folder_id, path, added_at)
		VALUES (2, 'Undertow', 'undertow', 'undertow', 2023, ?, ?, '/t/Undertow', ?)`, profile, tvRoot, now)
	exec("INSERT INTO seasons (series_id, number, monitored) VALUES (?, 1, 1)", sid)
	f1 := exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('episode', ?, '/t/Undertow/S01E01.mkv', ?, 7, ?)`, sid, int64(1)<<30, now)
	f2 := exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('episode', ?, '/t/Undertow/S01E02-E03.mkv', ?, 7, ?)`, sid, int64(1)<<30, now)
	for i, f := range []int64{f1, f2, f2} {
		exec(`INSERT INTO episodes (series_id, season_number, episode_number, title, monitored, file_id) VALUES (?, 1, ?, 'E', 1, ?)`, sid, i+1, f)
	}

	// An artist with one album and two 40 MiB tracks.
	aid := exec(`INSERT INTO artists (mbid, name, sort_name, clean_name, profile_id, metadata_profile_id, root_folder_id, path, added_at, monitored)
		VALUES ('00000000-0000-4000-8000-000000000001', 'The Northern Arc', 'northern arc, the', 'northernarc', ?, ?, ?, '/a/The Northern Arc', ?, 1)`, profile, meta, musicRoot, now)
	alb := exec(`INSERT INTO albums (artist_id, mbid, title, clean_title, primary_type, release_date, release_at, year, monitored, added_at)
		VALUES (?, '10000000-0000-4000-8000-000000000001', 'Glass Weather', 'glassweather', 'Album', '2022-01-01', 0, 2022, 1, ?)`, aid, now)
	rel := exec(`INSERT INTO album_releases (album_id, mbid, title, track_count) VALUES (?, '20000000-0000-4000-8000-000000000001', 'Glass Weather', 2)`, alb)
	for i := 1; i <= 2; i++ {
		tf := exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('track', ?, ?, ?, 7, ?)`,
			alb, "/a/The Northern Arc/Glass Weather/0"+string(rune('0'+i))+".flac", int64(40)<<20, now)
		exec(`INSERT INTO tracks (album_id, release_id, number, position, title, file_id) VALUES (?, ?, ?, ?, 'T', ?)`, alb, rel, i, i, tf)
	}

	var roots []map[string]any
	expect(t, c.do("GET", "/api/v1/root-folders", nil, &roots), http.StatusOK)
	got := map[int64]map[string]any{}
	for _, r := range roots {
		got[int64(r["id"].(float64))] = r
	}
	check := func(id int64, items float64, used int64) {
		t.Helper()
		r := got[id]
		if r["itemCount"] != items || int64(r["usedBytes"].(float64)) != used {
			t.Errorf("root %v: %v items, %v bytes; want %v and %d", r["path"], r["itemCount"], r["usedBytes"], items, used)
		}
	}
	check(filmRoot, 1, 3<<30)
	check(tvRoot, 1, 2<<30)
	check(musicRoot, 1, 80<<20)
	check(emptyTV, 0, 0)

	// Removal: refused while anything lives there, with how many.
	for id, word := range map[int64]string{filmRoot: "1 film", tvRoot: "1 series", musicRoot: "1 artist"} {
		var p map[string]any
		expect(t, c.do("DELETE", "/api/v1/root-folders/"+jsonNum(float64(id)), nil, &p), http.StatusConflict)
		if d, _ := p["detail"].(string); !strings.Contains(d, word) {
			t.Errorf("refusal for root %d: %v (want it to say %q)", id, p, word)
		}
	}
	expect(t, c.do("DELETE", "/api/v1/root-folders/"+jsonNum(float64(emptyTV)), nil, nil), http.StatusNoContent)
	var n int
	_ = h.app.DB.SQL.QueryRowContext(ctx, "SELECT count(*) FROM series WHERE root_folder_id IS NOT NULL").Scan(&n)
	if n != 1 {
		t.Errorf("series lost their root: %d", n)
	}

	// Every kind takes a default profile.
	var musicProfile int64
	_ = h.app.DB.SQL.QueryRowContext(ctx, "SELECT id FROM quality_profiles WHERE kind = 'music' ORDER BY id LIMIT 1").Scan(&musicProfile)
	expect(t, c.do("PUT", "/api/v1/root-folders/"+jsonNum(float64(musicRoot)), map[string]any{"defaultProfileId": musicProfile}, nil), http.StatusOK)
	expect(t, c.do("PUT", "/api/v1/root-folders/"+jsonNum(float64(musicRoot)), map[string]any{"defaultProfileId": profile}, nil), http.StatusUnprocessableEntity)
	expect(t, c.do("PUT", "/api/v1/root-folders/"+jsonNum(float64(tvRoot)), map[string]any{"defaultProfileId": profile}, nil), http.StatusOK)
	expect(t, c.do("GET", "/api/v1/root-folders", nil, &roots), http.StatusOK)
	for _, r := range roots {
		if int64(r["id"].(float64)) == tvRoot && r["defaultProfileId"] != float64(profile) {
			t.Errorf("TV root default profile: %v", r)
		}
	}
}
