package db_test

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// TestAlbumMbidPerArtistMigration is migration 00028 (field notes item 136,
// audit D1-4) on a database from before it: albums, editions and tracks
// are kept with their ids, the album id sequence too, and two artists can
// now each hold a release group they share, while one artist still can't
// hold it twice.
func TestAlbumMbidPerArtistMigration(t *testing.T) {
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
	for v, _ := d.SchemaVersion(ctx); v >= 28; v, _ = d.SchemaVersion(ctx) {
		if err := d.RollbackLast(ctx); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(q string, args ...any) error {
		_, err := d.SQL.ExecContext(ctx, q, args...)
		return err
	}
	must := func(q string, args ...any) {
		t.Helper()
		if err := exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'Lossless', 1, '[]', 1, 1)`)
	must(`INSERT INTO metadata_profiles (id, name, types_json, created_at) VALUES (1, 'Standard', '[]', 1)`)
	must(`INSERT INTO artists (id, mbid, name, sort_name, clean_name, profile_id, metadata_profile_id, path, added_at) VALUES (1, 'a1', 'One', 'One', 'one', 1, 1, '/music/One', 1)`)
	must(`INSERT INTO artists (id, mbid, name, sort_name, clean_name, profile_id, metadata_profile_id, path, added_at) VALUES (2, 'a2', 'Two', 'Two', 'two', 1, 1, '/music/Two', 1)`)
	must(`INSERT INTO albums (id, artist_id, mbid, title, clean_title, added_at) VALUES (5, 1, 'shared', 'Shared', 'shared', 1)`)
	must(`INSERT INTO album_releases (id, album_id, mbid, title) VALUES (9, 5, 'rel-shared', 'Shared')`)
	must(`UPDATE albums SET selected_release_id = 9 WHERE id = 5`)
	must(`INSERT INTO tracks (album_id, release_id, number, position, title) VALUES (5, 9, 1, 1, 'One')`)
	must(`UPDATE sqlite_sequence SET seq = 40 WHERE name = 'albums'`) // as 00022 may set it
	if err := exec(`INSERT INTO albums (artist_id, mbid, title, clean_title, added_at) VALUES (2, 'shared', 'Shared', 'shared', 1)`); err == nil {
		t.Fatal("before 00028 a second artist could take the shared album already")
	}

	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := d.SQL.QueryRowContext(ctx, `SELECT count(*) FROM albums a JOIN album_releases r ON r.id = a.selected_release_id JOIN tracks t ON t.release_id = r.id WHERE a.id = 5`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the album, its edition and its track after the migration: %d (%v)", n, err)
	}
	var id int64
	if err := d.SQL.QueryRowContext(ctx, `INSERT INTO albums (artist_id, mbid, title, clean_title, added_at) VALUES (2, 'shared', 'Shared', 'shared', 1) RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("the second artist can't hold the shared album: %v", err)
	}
	if id <= 40 {
		t.Errorf("the album id sequence was lost: the next album got %d", id)
	}
	if err := exec(`INSERT INTO album_releases (album_id, mbid, title) VALUES (?, 'rel-shared', 'Shared')`, id); err != nil {
		t.Errorf("the second artist's copy can't have the shared edition: %v", err)
	}
	if err := exec(`INSERT INTO albums (artist_id, mbid, title, clean_title, added_at) VALUES (2, 'shared', 'Shared', 'shared', 1)`); err == nil {
		t.Error("one artist took the same album twice")
	}
}
