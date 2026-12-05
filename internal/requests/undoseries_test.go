package requests

import (
	"context"
	"errors"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// Field notes item 134, R10-2: Undo on an approved series request deleted
// the series while its download was still on its way (films refuse this),
// leaving the download with nowhere to import. It's refused the same way.
func TestUndoKeepsASeriesWhoseDownloadIsOnItsWay(t *testing.T) {
	ctx := context.Background()
	s, _ := requestWorld(t, "searching", false)
	exec := func(q string, args ...any) {
		if _, err := s.DB.SQL.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	s.Films = &library.Films{DB: s.DB, Log: s.Log, Bus: s.Bus, Profiles: &library.Profiles{DB: s.DB}}
	s.Series = &library.Series{DB: s.DB, Log: s.Log, Bus: s.Bus, Profiles: &library.Profiles{DB: s.DB}}
	exec(`INSERT INTO download_clients (id, kind, name, host, port, created_at) VALUES (1, 'qbittorrent', 'q', 'h', 1, 1)`)
	exec(`INSERT INTO series (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (7, 900100, 'Undertow', 'undertow', 'undertow', 900, '/media/tv/Undertow', 1)`)
	exec(`INSERT INTO episodes (series_id, season_number, episode_number) VALUES (7, 1, 1), (7, 1, 2)`)
	exec(`INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, title, status, grabbed_at, updated_at) VALUES (1, 's1', 'torrent', 'series', 7, 'Undertow.S01.1080p', 'downloading', 1, 1)`)
	exec(`INSERT INTO requests (id, user_id, kind, tmdb_id, title, year, item_id, added_item, status, created_at, updated_at) VALUES (2, 1, 'series', 900100, 'Undertow', 2025, 7, 1, 'searching', 1, 1)`)
	owner := users.User{ID: 1, Role: users.RoleOwner, DisplayName: "H"}
	_, err := s.Undo(ctx, owner, 2)
	var p *library.Problem
	if !errors.As(err, &p) || p.Status != 409 {
		t.Fatalf("Undo while the series downloads: %v, want 409 Already downloading", err)
	}
	if _, err := s.DB.Q.GetSeries(ctx, 7); err != nil {
		t.Fatalf("the series was deleted while its download is on its way: %v", err)
	}
	if r, _ := s.DB.Q.GetRequest(ctx, 2); r.Status != "searching" {
		t.Errorf("the request moved to %s", r.Status)
	}
	// Once the download is gone, Undo removes the series it added.
	exec(`UPDATE downloads SET status = 'removed' WHERE download_id = 's1'`)
	if _, err := s.Undo(ctx, owner, 2); err != nil {
		t.Fatalf("Undo with nothing on its way: %v", err)
	}
	if _, err := s.DB.Q.GetSeries(ctx, 7); err == nil {
		t.Error("the series it added should go")
	}
}
