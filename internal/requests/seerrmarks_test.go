package requests

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// TestSeerrMarksThatFailAreRetried is item 168 (TestImportLinksFilesInPlace
// timed out "waiting for the carried Seerr requests"): every mark of a
// carried Seerr user or request as brought in ignored its error, so a write
// the busy database turned down left the item carried for good, with
// nothing in the log and no retry, while the user or request was already
// in. A mark that fails now counts as waiting (the sync tries again 30 s
// later) and says so in the log; a user and its mark commit together, so
// the retry brings them in once; a request already in is found and marked.
func TestSeerrMarksThatFailAreRetried(t *testing.T) {
	s, d := seerrWorld(t, 3)
	ctx := context.Background()
	var logs bytes.Buffer
	s.Log = slog.New(slog.NewTextHandler(&logs, nil))
	s.Users = &users.Service{DB: d, Clock: s.Clock, Log: s.Log}
	carry := func(id int, mapTo string) {
		t.Helper()
		raw, _ := json.Marshal(map[string]any{"user": map[string]any{"id": id, "displayName": "Sam", "email": "sam@example.test"},
			"mapTo": mapTo, "role": "member", "signIn": "local"})
		if _, err := d.SQL.ExecContext(ctx, `INSERT INTO migrate_items (source, kind, source_id, run_id, app, outcome, payload_json, at)
			VALUES ('seerr', 'user', ?, 1, 'seerr', 'carried', ?, 1)`, id, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	carry(1, "owner")
	carry(2, "")
	// Request 2 is Sam's.
	raw, _ := json.Marshal(map[string]any{"id": 2, "status": 2, "type": "movie", "createdAt": "2026-11-01T10:00:00Z",
		"updatedAt": "2026-11-02T10:00:00Z", "media": map[string]any{"tmdbId": 900002, "status": 3}, "requestedBy": map[string]any{"id": 2}})
	if _, err := d.SQL.ExecContext(ctx, `UPDATE migrate_items SET payload_json = ? WHERE kind = 'request' AND source_id = '2'`, string(raw)); err != nil {
		t.Fatal(err)
	}
	busyOnce := map[string]bool{"user:2": true, "request:2": true}
	s.failMark = func(it dbgen.MigrateItem) error {
		if busyOnce[it.Kind+":"+it.SourceID] {
			delete(busyOnce, it.Kind+":"+it.SourceID)
			return errors.New("database is locked (5) (SQLITE_BUSY)")
		}
		return nil
	}

	// 1: Sam's mark is turned down: Sam isn't in (it rolls back), and the
	// requests wait for the user.
	if _, err := s.ConsumeSeerr(ctx); !errors.Is(err, ErrSeerrWaiting) {
		t.Fatalf("first sync: %v, want ErrSeerrWaiting", err)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM users WHERE display_name = 'Sam'"); n != 0 {
		t.Fatalf("Sam came in though the mark was turned down: %d", n)
	}
	// 2: Sam comes in, once; request 2's mark is turned down.
	if _, err := s.ConsumeSeerr(ctx); !errors.Is(err, ErrSeerrWaiting) {
		t.Fatalf("second sync: %v, want ErrSeerrWaiting", err)
	}
	// 3: request 2 is found already in, and marked.
	if res, err := s.ConsumeSeerr(ctx); err != nil {
		t.Fatalf("third sync: %+v %v", res, err)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM migrate_items WHERE source = 'seerr' AND (consumed_at IS NULL OR consumed_at = 0)"); n != 0 {
		t.Errorf("%d carried Seerr items were never marked as brought in", n)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM users WHERE display_name = 'Sam'"); n != 1 {
		t.Errorf("Sam came in %d times", n)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM requests"); n != 3 {
		t.Errorf("requests = %d, want 3", n)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM requests r JOIN users u ON u.id = r.user_id WHERE r.seerr_id = 2 AND u.display_name = 'Sam'"); n != 1 {
		t.Errorf("request 2 isn't Sam's")
	}
	if l := logs.String(); strings.Count(l, "couldn't be marked as brought in") != 2 || !strings.Contains(l, "the next sync tries again") {
		t.Errorf("the turned-down marks aren't in the log:\n%s", l)
	}
}
