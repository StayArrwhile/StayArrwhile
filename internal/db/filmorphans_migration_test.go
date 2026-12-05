package db_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// TestFilmFileOrphansMigration is migration 00031 (field notes item 127,
// audit R3-5): file records of films removed before v0.4.3 go; a film's
// own record stays.
func TestFilmFileOrphansMigration(t *testing.T) {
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
	for v, _ := d.SchemaVersion(ctx); v >= 31; v, _ = d.SchemaVersion(ctx) {
		if err := d.RollbackLast(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'Any', 1, '[]', 1, 1)`,
		`INSERT INTO films (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 100, 'Kept', 'Kept', 'kept', 1, '/films/Kept', 1)`,
		`INSERT INTO media_files (kind, item_id, path, size, quality_id, languages_json, mediainfo_json, date_added) VALUES ('film', 1, '/films/Kept/Kept.mkv', 1, 3, '[]', '{}', 1)`,
		`INSERT INTO media_files (kind, item_id, path, size, quality_id, languages_json, mediainfo_json, date_added) VALUES ('film', 7, '/films/Gone/Gone.mkv', 1, 3, '[]', '{}', 1)`,
	} {
		if _, err := d.SQL.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	var paths []string
	rows, err := d.SQL.QueryContext(ctx, `SELECT path FROM media_files ORDER BY path`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "/films/Kept/Kept.mkv" {
		t.Fatalf("file records after the migration: %v, want only the kept film's", paths)
	}
}
