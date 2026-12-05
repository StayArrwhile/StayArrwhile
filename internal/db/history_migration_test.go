package db_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// TestHistoryChangedMigration (00020, F29): the history table is rebuilt to
// allow 'changed' lines; every row and column, and the indexes, survive.
func TestHistoryChangedMigration(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	// Stand in for a v0.4.0 database (schema 19): undo every migration from
	// 00020 on, write history, migrate. By version, not by count: the
	// numbers can have gaps while lanes land (v0.4.3).
	for v, _ := d.SchemaVersion(ctx); v >= 20; v, _ = d.SchemaVersion(ctx) {
		if err := d.RollbackLast(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ := d.SchemaVersion(ctx); v != 19 {
		t.Fatalf("rolled back to schema %d, want 19", v)
	}
	if _, err := d.SQL.ExecContext(ctx, `INSERT INTO history (at, item_kind, item_id, event, source_title, quality_id, data_json, series_id, artist_id)
		VALUES (5, 'episode', 7, 'imported', 'Undertow.S02E03', 9, '{"x":1}', 3, 0), (6, 'album', 8, 'grabbed', 'evermore', 0, '{}', 0, 4)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SQL.ExecContext(ctx, `INSERT INTO history (at, item_kind, item_id, event) VALUES (7, 'film', 1, 'changed')`); err == nil {
		t.Fatal("v0.4.0's history took a 'changed' line")
	}
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	var n int
	var src, data string
	var series, artist int64
	if err := d.SQL.QueryRowContext(ctx, `SELECT count(*) FROM history`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows after the migration: %d, %v", n, err)
	}
	if err := d.SQL.QueryRowContext(ctx, `SELECT source_title, data_json, series_id FROM history WHERE item_kind = 'episode'`).Scan(&src, &data, &series); err != nil ||
		src != "Undertow.S02E03" || data != `{"x":1}` || series != 3 {
		t.Fatalf("episode row: %q %q %d %v", src, data, series, err)
	}
	if err := d.SQL.QueryRowContext(ctx, `SELECT artist_id FROM history WHERE item_kind = 'album'`).Scan(&artist); err != nil || artist != 4 {
		t.Fatalf("album row: %d %v", artist, err)
	}
	if _, err := d.SQL.ExecContext(ctx, `INSERT INTO history (at, item_kind, item_id, event) VALUES (7, 'film', 1, 'changed')`); err != nil {
		t.Fatalf("a 'changed' line: %v", err)
	}
	if _, err := d.SQL.ExecContext(ctx, `INSERT INTO history (at, item_kind, item_id, event) VALUES (7, 'film', 1, 'nonsense')`); err == nil {
		t.Fatal("the check is gone")
	}
	if err := d.SQL.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'index' AND tbl_name = 'history' AND name LIKE 'history_%'`).Scan(&n); err != nil || n != 4 {
		t.Fatalf("history indexes: %d, %v", n, err)
	}
}
