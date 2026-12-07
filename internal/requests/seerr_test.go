package requests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// seerrWorld is a migrated database with an owner and n carried Seerr
// requests, as a Phase 3 import leaves them.
func seerrWorld(t *testing.T, n int) (*Service, *db.DB) {
	t.Helper()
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
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.SQL.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec(`INSERT INTO users (username, display_name, role, created_at, updated_at) VALUES ('owner', 'H', 'owner', 1, 1)`)
	exec(`INSERT INTO migrate_runs (id, status, started_at) VALUES (1, 'done', 1)`)
	for i := 1; i <= n; i++ {
		raw, _ := json.Marshal(map[string]any{"id": i, "status": 2, "type": "movie", "createdAt": "2026-11-01T10:00:00Z",
			"updatedAt": "2026-11-02T10:00:00Z", "media": map[string]any{"tmdbId": 900000 + i, "status": 3}})
		exec(`INSERT INTO migrate_items (source, kind, source_id, run_id, app, outcome, payload_json, at)
			VALUES ('seerr', 'request', ?, 1, 'seerr', 'carried', ?, 1)`, fmt.Sprint(i), string(raw))
	}
	return &Service{DB: d, Clock: clock.NewFake(time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)), Log: log}, d
}

func count(t *testing.T, d *db.DB, q string) int {
	t.Helper()
	var n int
	if err := d.SQL.QueryRow(q).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestSeerrRequestsSurviveABusyDatabase is the cause of the flaky
// TestImportLinksFilesInPlace ("40 of 41 Seerr requests, all 45 carried
// items consumed", v0.1.4 CI): when another job (the series import) holds
// SQLite's write lock past the 5 s busy timeout, saving a carried request
// fails, and it used to be marked "skipped" for good, so it never came in.
// Now a request that can't be saved stays carried and the run reports it,
// so the next request sync brings it in; nothing is lost.
func TestSeerrRequestsSurviveABusyDatabase(t *testing.T) {
	if testing.Short() {
		t.Skip("holds the write lock past the 5 s busy timeout")
	}
	s, d := seerrWorld(t, 3)
	ctx := context.Background()
	// Another writer holds the lock (BEGIN IMMEDIATE) longer than the busy
	// timeout, as a long series import transaction under load does.
	conn, err := d.SQL.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		t.Fatal(err)
	}
	release, released := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(released)
		<-release
		_, _ = conn.ExecContext(ctx, "COMMIT")
		_ = conn.Close()
	}()
	res, err := s.ConsumeSeerr(ctx)
	close(release)
	if err == nil {
		t.Errorf("a run that couldn't save the requests reported no error (%+v)", res)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM migrate_items WHERE kind = 'request' AND consumed_at > 0 AND reason LIKE 'skipped%'"); n != 0 {
		t.Fatalf("%d requests were marked skipped for good while the database was busy", n)
	}
	// The next sync, with the lock free, brings every one in.
	<-released
	if _, err := s.ConsumeSeerr(ctx); err != nil {
		t.Fatal(err)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM requests WHERE source = 'seerr'"); n != 3 {
		t.Errorf("requests = %d, want 3", n)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM migrate_items WHERE kind = 'request' AND consumed_at = 0"); n != 0 {
		t.Errorf("%d requests still carried", n)
	}
}

// TestSeerrRequestsAllComeIn: with nothing in the way, every carried
// request comes in once, and a second run adds nothing.
func TestSeerrRequestsAllComeIn(t *testing.T) {
	s, d := seerrWorld(t, 5)
	ctx := context.Background()
	res, err := s.ConsumeSeerr(ctx)
	if err != nil || res.Requests != 5 {
		t.Fatalf("first run: %+v %v", res, err)
	}
	res, err = s.ConsumeSeerr(ctx)
	if err != nil || res.Requests != 0 {
		t.Fatalf("second run: %+v %v", res, err)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM requests"); n != 5 {
		t.Errorf("requests = %d", n)
	}
}

// TestACarriedSeerrAdminComesInAsAMember: only the owner makes admins, so
// a carried Seerr user comes in as a member, whatever role they had in
// Seerr or their carried item says. The owner promotes whoever should be
// an admin.
func TestACarriedSeerrAdminComesInAsAMember(t *testing.T) {
	s, d := seerrWorld(t, 0)
	ctx := context.Background()
	s.Users = &users.Service{DB: d, Clock: s.Clock, Log: s.Log}
	raw, _ := json.Marshal(map[string]any{"user": map[string]any{"id": 2, "displayName": "Mia", "permissions": 2, "userType": 3,
		"jellyfinUserId": "a1000000-0000-0000-0000-000000000003", "jellyfinUsername": "mia"}, "mapTo": "new", "role": "admin", "signIn": "jellyfin"})
	if _, err := d.SQL.ExecContext(ctx, `INSERT INTO migrate_items (source, kind, source_id, run_id, app, outcome, payload_json, at)
		VALUES ('seerr', 'user', '2', 1, 'seerr', 'carried', ?, 1)`, string(raw)); err != nil {
		t.Fatal(err)
	}
	if res, err := s.ConsumeSeerr(ctx); err != nil || res.Users != 1 {
		t.Fatalf("sync: %+v %v", res, err)
	}
	var role, source string
	if err := d.SQL.QueryRow(`SELECT role, auth_source FROM users WHERE display_name = 'Mia'`).Scan(&role, &source); err != nil || role != "member" || source != "jellyfin" {
		t.Fatalf("Mia came in as %q (signing in with %q): %v", role, source, err)
	}
}
