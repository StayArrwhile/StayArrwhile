package api

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// A film's page read the film, then its file: an upgrade or a replace
// committed between the two (it points the film at its new file and deletes
// the old file's row at once), and the page said "on disk" with no file.
// The file read follows the film to its new file.
func TestAFilmsPageFollowsItsFileThroughAReplace(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "stayarrwhile.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if err := d.Migrate(ctx, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'HD-1080p', 7, '[]', 1, 1)`,
		`INSERT INTO media_files (id, kind, item_id, path, size, quality_id, date_added) VALUES (1, 'film', 1, '/films/Northlight (2024)/old.mkv', 1, 7, 1)`,
		`INSERT INTO films (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at, file_id)
			VALUES (1, 812001, 'Northlight', 'northlight', 'northlight', 1, '/films/Northlight (2024)', 1, 1)`,
	} {
		if _, err := d.SQL.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	s := &Server{Deps: Deps{DB: d}}
	stale, err := d.Q.GetFilm(ctx, 1) // the page has read the film
	if err != nil {
		t.Fatal(err)
	}
	// The import replaces the file, as importer.go does, in one transaction.
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO media_files (id, kind, item_id, path, size, quality_id, date_added) VALUES (2, 'film', 1, '/films/Northlight (2024)/new.mkv', 2, 7, 2)`,
		`UPDATE films SET file_id = 2 WHERE id = 1`,
		`DELETE FROM media_files WHERE id = 1`,
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	mf, ok := s.filmFile(ctx, &stale)
	if !ok || mf.ID != 2 || stale.FileID == nil || *stale.FileID != 2 {
		t.Fatalf("the film's file after a replace: %v %+v (film's file id %v); want the new file", ok, mf, stale.FileID)
	}
}
