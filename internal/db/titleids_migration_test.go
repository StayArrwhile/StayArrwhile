package db_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// TestTitleIDsMigration is migration 00022 (field notes item 136, audit
// D1-1) on a v0.4.2 database: the six title tables are rebuilt with
// AUTOINCREMENT, every row of theirs and of the tables pointing at them is
// still there, foreign keys still cascade to the new tables, and the next
// title's id is above any id still named elsewhere, such as the history
// and download of a film removed before the upgrade.
func TestTitleIDsMigration(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "stayarrwhile.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	for {
		v, err := d.SchemaVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if v < 22 {
			break
		}
		if err := d.RollbackLast(ctx); err != nil {
			t.Fatal(err)
		}
	}
	tableSQL := func(name string) string {
		t.Helper()
		var s string
		if err := d.SQL.QueryRowContext(ctx, "SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	titles := []string{"films", "series", "episodes", "artists", "albums", "tracks"}
	for _, tb := range titles {
		if strings.Contains(tableSQL(tb), "AUTOINCREMENT") {
			t.Fatalf("rolled back, %s still has AUTOINCREMENT", tb)
		}
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.SQL.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// A v0.4.2 library: three films (the newest, 3, removed), an older
	// film 7 removed long ago that history still names, a series with a
	// season, an episode and a scene mapping, an artist with an album, its
	// edition and a track.
	exec(`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'Any', 1, '[]', 1, 1)`)
	exec(`INSERT INTO metadata_profiles (id, name, types_json, created_at) VALUES (1, 'Standard', '[]', 1)`)
	for i, title := range []string{"Older", "Northlight", "Removed"} {
		exec(`INSERT INTO films (tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (?, ?, ?, ?, 1, ?, 1)`, 100+i, title, title, title, "/films/"+title)
	}
	exec(`INSERT INTO download_clients (id, kind, name, host, port, created_at) VALUES (1, 'qbittorrent', 'q', 'h', 1, 1)`)
	exec(`INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, title, status, grabbed_at, updated_at) VALUES (1, 'abc', 'torrent', 'film', 3, 'Removed.2020.1080p', 'downloading', 1, 1)`)
	exec(`DELETE FROM films WHERE id = 3`)
	exec(`INSERT INTO history (at, item_kind, item_id, event) VALUES (1, 'film', 7, 'imported')`)
	exec(`INSERT INTO series (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 200, 'Undertow', 'Undertow', 'undertow', 1, '/tv/Undertow', 1)`)
	exec(`INSERT INTO seasons (series_id, number) VALUES (1, 1)`)
	exec(`INSERT INTO episodes (series_id, season_number, episode_number) VALUES (1, 1, 1)`)
	exec(`INSERT INTO scene_mappings (series_id, season_number, episode_number) VALUES (1, 1, 1)`)
	exec(`INSERT INTO artists (id, mbid, name, sort_name, clean_name, profile_id, metadata_profile_id, path, added_at) VALUES (1, 'ar-1', 'Halyard', 'Halyard', 'halyard', 1, 1, '/music/Halyard', 1)`)
	exec(`INSERT INTO albums (id, artist_id, mbid, title, clean_title, added_at) VALUES (1, 1, 'al-1', 'Low Water', 'low water', 1)`)
	exec(`INSERT INTO album_releases (id, album_id, mbid, title) VALUES (1, 1, 'rel-1', 'Low Water')`)
	exec(`INSERT INTO tracks (album_id, release_id, number, position, title) VALUES (1, 1, 1, 1, 'Slack Tide')`)
	counts := func() map[string]int {
		out := map[string]int{}
		for _, tb := range append(titles, "seasons", "scene_mappings", "album_releases", "downloads", "history") {
			var n int
			if err := d.SQL.QueryRowContext(ctx, "SELECT count(*) FROM "+tb).Scan(&n); err != nil {
				t.Fatal(err)
			}
			out[tb] = n
		}
		return out
	}
	indexes := func() map[string]bool {
		rows, err := d.SQL.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'index' AND tbl_name IN ('films', 'series', 'episodes', 'artists', 'albums', 'tracks')")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		out := map[string]bool{}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			out[n] = true
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before, ixBefore := counts(), indexes()

	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	for _, tb := range titles {
		if !strings.Contains(tableSQL(tb), "AUTOINCREMENT") {
			t.Errorf("%s has no AUTOINCREMENT: %s", tb, tableSQL(tb))
		}
	}
	if after := counts(); len(after) != len(before) {
		t.Fatal("counts differ in shape")
	} else {
		for k, v := range before {
			if after[k] != v {
				t.Errorf("%s: %d rows after the migration, %d before", k, after[k], v)
			}
		}
	}
	// Every index is still there (later migrations may add some).
	ixAfter := indexes()
	for name := range ixBefore {
		if !ixAfter[name] && !strings.HasPrefix(name, "sqlite_autoindex_") {
			t.Errorf("index %s is gone after the migration", name)
		}
	}
	rows, err := d.SQL.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() { _ = rows.Close() }()
		if rows.Next() {
			t.Error("foreign key check found a broken reference after the migration")
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}()

	// The next film is above both the removed newest film (3, still named
	// by its download) and the one only history remembers (7).
	var id int64
	if err := d.SQL.QueryRowContext(ctx, `INSERT INTO films (tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (300, 'New', 'New', 'new', 1, '/films/New', 1) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if id <= 7 {
		t.Errorf("the next film got id %d, which a removed film's rows still name", id)
	}

	// Foreign keys are on again and point at the rebuilt tables: removing
	// the series and the artist takes their rows with them.
	exec(`DELETE FROM series WHERE id = 1`)
	exec(`DELETE FROM artists WHERE id = 1`)
	for _, tb := range []string{"seasons", "episodes", "scene_mappings", "albums", "album_releases", "tracks"} {
		var n int
		if err := d.SQL.QueryRowContext(ctx, "SELECT count(*) FROM "+tb).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 0 {
			t.Errorf("%s: %d rows left after removing their series or artist (foreign keys off, or pointing at the old table)", tb, n)
		}
	}
}
