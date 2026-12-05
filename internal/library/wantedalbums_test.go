package library

import (
	"context"
	"fmt"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestWantedAlbumsLeaveOutTheQueue is audit D1-3 (field notes item 136):
// the missing-album search's list kept albums with a download in flight or
// held in Needs you. Twenty of them, searched longest ago, filled the batch
// of 20 and were each skipped, unmarked, so the search searched no album,
// run after run. They are now left out, as films' are.
func TestWantedAlbumsLeaveOutTheQueue(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.SQL.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'Lossless', 1, '[]', 1, 1)`)
	exec(`INSERT INTO metadata_profiles (id, name, types_json, created_at) VALUES (1, 'Standard', '[]', 1)`)
	exec(`INSERT INTO artists (id, mbid, name, sort_name, clean_name, profile_id, metadata_profile_id, path, added_at) VALUES (1, 'ar', 'A', 'A', 'a', 1, 1, '/music/A', 1)`)
	exec(`INSERT INTO download_clients (id, kind, name, host, port, created_at) VALUES (1, 'qbittorrent', 'q', 'h', 1, 1)`)
	for i := 1; i <= 21; i++ {
		searched := 1000
		if i == 21 {
			searched = 5000
		}
		exec(`INSERT INTO albums (id, artist_id, mbid, title, clean_title, release_at, added_at, last_search_at) VALUES (?, 1, ?, ?, ?, 1, 1, ?)`,
			i, fmt.Sprintf("al-%d", i), fmt.Sprintf("Album %d", i), fmt.Sprintf("album %d", i), searched)
		exec(`INSERT INTO album_releases (id, album_id, mbid, title) VALUES (?, ?, ?, 'x')`, i, i, fmt.Sprintf("rel-%d", i))
		exec(`UPDATE albums SET selected_release_id = ? WHERE id = ?`, i, i)
		exec(`INSERT INTO tracks (album_id, release_id, number, position, title) VALUES (?, ?, 1, 1, 'Track')`, i, i)
		if i <= 20 {
			exec(`INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, title, status, grabbed_at, updated_at) VALUES (1, ?, 'torrent', 'album', ?, 'x', 'blocked', 1, 1)`,
				fmt.Sprintf("h%d", i), i)
		}
	}
	wanted, err := d.Q.ListWantedAlbums(ctx, dbgen.ListWantedAlbumsParams{Now: 10_000, Lim: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(wanted) != 1 || wanted[0].ID != 21 {
		t.Fatalf("the missing search's batch is %d albums, the first %v; want only Album 21, the one with nothing queued", len(wanted), wanted)
	}
}

// TestWantedEpisodesLeaveOutTheQueue is audit D1-2's other half (field
// notes item 136): an episode already downloading, alone or in a season
// pack, stayed on the missing search's list and was searched again.
func TestWantedEpisodesLeaveOutTheQueue(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.SQL.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'HD', 1, '[]', 1, 1)`)
	exec(`INSERT INTO series (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 200, 'Undertow', 'Undertow', 'undertow', 1, '/tv/Undertow', 1)`)
	for ep := 1; ep <= 4; ep++ {
		exec(`INSERT INTO episodes (id, series_id, season_number, episode_number, air_date_utc) VALUES (?, 1, 1, ?, 100)`, ep, ep)
	}
	exec(`INSERT INTO download_clients (id, kind, name, host, port, created_at) VALUES (1, 'qbittorrent', 'q', 'h', 1, 1)`)
	// E1 and E2 in a pack downloading; E3 alone, blocked; E4 nothing.
	exec(`INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, item_ids_json, title, status, grabbed_at, updated_at) VALUES (1, 'p', 'torrent', 'series', 1, '[1,2]', 'pack', 'downloading', 1, 1)`)
	exec(`INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, item_ids_json, title, status, grabbed_at, updated_at) VALUES (1, 'e', 'torrent', 'series', 1, '[3]', 'e3', 'blocked', 1, 1)`)
	wanted, err := d.Q.ListWantedEpisodes(ctx, dbgen.ListWantedEpisodesParams{Now: 1000, Lim: 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(wanted) != 1 || wanted[0].ID != 4 {
		t.Fatalf("wanted episodes %v, want only E4 (the others are in the queue)", wanted)
	}
}
