package db_test

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// TestWatchlistLedgerMigration (00025, field notes item 134 R10-1): the
// Plex watchlist ledger is keyed by person and title, not by the server
// row, so removing and reconnecting Plex keeps it. Rows of one title from
// two servers merge into the one seen last, with the earliest first_seen.
func TestWatchlistLedgerMigration(t *testing.T) {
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
	for v, _ := d.SchemaVersion(ctx); v >= 25; v, _ = d.SchemaVersion(ctx) {
		if err := d.RollbackLast(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, q := range []string{
		`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (1, 'h', 'H', 'owner', 1, 1)`,
		`INSERT INTO media_servers (id, kind, name, url, created_at, updated_at) VALUES (2, 'plex', 'Old', 'http://a', 1, 1), (3, 'plex', 'New', 'http://b', 1, 1)`,
		`INSERT INTO watchlist_items (user_id, server_id, guid, kind, title, outcome, first_seen, last_seen) VALUES
			(1, 2, 'plex://movie/kite', 'film', 'Kite Season', 'declined', 100, 200),
			(1, 3, 'plex://movie/kite', 'film', 'Kite Season', 'requested', 150, 300),
			(1, 2, 'plex://movie/glass', 'film', 'Glass Harbour', 'requested', 50, 60)`,
	} {
		if _, err := d.SQL.ExecContext(ctx, q); err != nil {
			t.Fatal(q, err)
		}
	}
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	var n, server, first int
	var outcome string
	if err := d.SQL.QueryRowContext(ctx, `SELECT count(*) FROM watchlist_items`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows after the migration: %d, %v", n, err)
	}
	if err := d.SQL.QueryRowContext(ctx, `SELECT server_id, outcome, first_seen FROM watchlist_items WHERE guid = 'plex://movie/kite'`).Scan(&server, &outcome, &first); err != nil ||
		server != 3 || outcome != "requested" || first != 100 {
		t.Fatalf("the merged row: server %d, %s, first seen %d, %v", server, outcome, first, err)
	}
	// Removing a server keeps what its sync saw.
	if _, err := d.SQL.ExecContext(ctx, `DELETE FROM media_servers`); err != nil {
		t.Fatal(err)
	}
	if err := d.SQL.QueryRowContext(ctx, `SELECT count(*) FROM watchlist_items`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("rows after removing the servers: %d, %v", n, err)
	}
	if _, err := d.SQL.ExecContext(ctx, `INSERT INTO watchlist_items (user_id, server_id, guid, kind, title, outcome, first_seen, last_seen)
		VALUES (1, 9, 'plex://movie/glass', 'film', 'Glass Harbour', 'requested', 1, 1)`); err == nil {
		t.Fatal("two rows for one person and title")
	}
}
