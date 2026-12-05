package db_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// TestSpokenRefreshDueMigration is migration 00036 (item 181a): a library
// upgraded with titles in it has one metadata refresh marked due, so its
// titles' spoken languages are filled in at its next start; a new install
// (no titles when it migrates) is never marked.
func TestSpokenRefreshDueMigration(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	due := func(t *testing.T, d *db.DB) bool {
		t.Helper()
		var n int
		if err := d.SQL.QueryRowContext(ctx, `SELECT count(*) FROM settings WHERE key = 'metadata.spoken_refresh_due' AND value_json = 'true'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	open := func(t *testing.T) *db.DB {
		t.Helper()
		d, err := db.Open(ctx, filepath.Join(t.TempDir(), "stayarrwhile.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.Close() })
		if err := d.Migrate(ctx, log); err != nil {
			t.Fatal(err)
		}
		return d
	}

	t.Run("a new install", func(t *testing.T) {
		if d := open(t); due(t, d) {
			t.Fatal("a new install has a metadata refresh marked due")
		}
	})
	t.Run("an upgraded library", func(t *testing.T) {
		d := open(t)
		for v, _ := d.SchemaVersion(ctx); v >= 35; v, _ = d.SchemaVersion(ctx) {
			if err := d.RollbackLast(ctx); err != nil {
				t.Fatal(err)
			}
		}
		for _, q := range []string{
			`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'Any', 1, '[]', 1, 1)`,
			`INSERT INTO films (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 812041, 'Tidehouse', 'Tidehouse', 'tidehouse', 1, '/films/Tidehouse', 1)`,
		} {
			if _, err := d.SQL.ExecContext(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		if err := d.Migrate(ctx, log); err != nil {
			t.Fatal(err)
		}
		if !due(t, d) {
			t.Fatal("an upgraded library with a film has no metadata refresh marked due")
		}
	})
}
