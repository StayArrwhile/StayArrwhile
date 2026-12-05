package requests

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// requestWorld is a migrated database with an owner, one film (id 1, on
// disk when onDisk) and one request for it (id 1) in status.
func requestWorld(t *testing.T, status string, onDisk bool) (*Service, dbgen.Request) {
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
	exec(`INSERT INTO users (id, username, display_name, role, created_at, updated_at) VALUES (1, 'owner', 'H', 'owner', 1, 1)`)
	exec(`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (900, 'Hardening', 7, '[]', 1, 1)`)
	exec(`INSERT INTO films (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 812001, 'Northlight', 'northlight', 'northlight', 900, '/media/films/Northlight (2024)', 1)`)
	if onDisk {
		exec(`INSERT INTO media_files (id, kind, item_id, path, size, quality_id, date_added) VALUES (1, 'film', 1, '/media/films/Northlight (2024)/Northlight.mkv', 1, 7, 1)`)
		exec(`UPDATE films SET file_id = 1 WHERE id = 1`)
	}
	exec(`INSERT INTO requests (id, user_id, kind, tmdb_id, title, year, item_id, status, created_at, updated_at) VALUES (1, 1, 'film', 812001, 'Northlight', 2024, 1, ?, 1, 1)`, status)
	clk := clock.NewFake(time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC))
	s := &Service{DB: d, Clock: clk, Log: log, Bus: events.New(clk.Now)}
	r, err := d.Q.GetRequest(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s, r
}

func requestStatus(t *testing.T, s *Service) string {
	t.Helper()
	r, err := s.DB.Q.GetRequest(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	return r.Status
}

// published counts events of one type from now on.
func published(t *testing.T, s *Service, typ string) func() int {
	t.Helper()
	sub := s.Bus.Subscribe(64, func(e events.Event) bool { return e.Type == typ })
	t.Cleanup(sub.Close)
	return func() int { return len(sub.C) }
}

// TestRequestAvailableIsAnnouncedOnce (v0.2.3, hardening R1): after an
// import, the bus subscriber and the scheduled request sync each reconcile
// the request from their own read. Both marked it available and both
// published request.available, so the requester was told twice.
func TestRequestAvailableIsAnnouncedOnce(t *testing.T) {
	ctx := context.Background()
	s, read := requestWorld(t, "searching", true)
	told := published(t, s, EventAvailable)
	first := s.reconcile(ctx, read)  // the subscriber, after import.done
	second := s.reconcile(ctx, read) // the scheduled sync, from the row it listed a moment earlier
	if !first || second {
		t.Errorf("reconcile changed the request %v then %v, want true then false", first, second)
	}
	if n := told(); n != 1 {
		t.Errorf("request.available published %d times, want once", n)
	}
	if got := requestStatus(t, s); got != Available {
		t.Errorf("status = %s", got)
	}
}

// TestStaleReconcileDoesNotUndo (v0.2.3, hardening R2): "searching" was
// written from a row read as approved, whatever the request had become, so
// it could turn an available request back to searching (announced again on
// the next pass) or revive one the owner had just undone or declined.
func TestStaleReconcileDoesNotUndo(t *testing.T) {
	ctx := context.Background()
	for _, meanwhile := range []string{Available, Pending, Declined} {
		s, read := requestWorld(t, "approved", false) // released, not on disk: an approved request moves to searching
		if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE requests SET status = ?", meanwhile); err != nil {
			t.Fatal(err)
		}
		changed := published(t, s, EventChanged)
		if s.reconcile(ctx, read) {
			t.Errorf("a stale reconcile reported a change over %s", meanwhile)
		}
		if got := requestStatus(t, s); got != meanwhile {
			t.Errorf("status = %s, want %s kept", got, meanwhile)
		}
		if n := changed(); n != 0 {
			t.Errorf("request.changed published %d times over %s, want none", n, meanwhile)
		}
	}
	// Nothing in between: approved moves on to searching as before.
	s, read := requestWorld(t, "approved", false)
	if !s.reconcile(ctx, read) || requestStatus(t, s) != Searching {
		t.Errorf("an ordinary reconcile left %s", requestStatus(t, s))
	}
}

// TestDeclineDoesNotOverwriteAnApproval (v0.2.3, hardening R3): Approve and
// Decline checked the status they read, then wrote unconditionally. Two
// admins deciding at once could leave a title added to the library under a
// request that says declined.
func TestDeclineDoesNotOverwriteAnApproval(t *testing.T) {
	ctx := context.Background()
	s, read := requestWorld(t, "pending", false)
	// The other admin's approval lands after this one read the request.
	if _, err := s.DB.SQL.ExecContext(ctx, "UPDATE requests SET status = 'searching', decided_by = 1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.decide(ctx, users.User{ID: 1, Role: users.RoleOwner, DisplayName: "H"}, read, false, 0, "no", false); err == nil {
		t.Error("declining a request that had just been approved reported no error")
	}
	if got := requestStatus(t, s); got != Searching {
		t.Errorf("status = %s, want the approval (searching) kept", got)
	}
}

// TestItemRemovedLeavesADecidedRequest (v0.2.3, hardening R5).
func TestItemRemovedLeavesADecidedRequest(t *testing.T) {
	ctx := context.Background()
	s, _ := requestWorld(t, "searching", false)
	changed := published(t, s, EventChanged)
	s.itemRemoved(ctx, "film", 1)
	if got := requestStatus(t, s); got != Failed {
		t.Fatalf("status = %s, want failed after its film was removed", got)
	}
	if n := changed(); n != 1 {
		t.Errorf("request.changed published %d times, want 1", n)
	}
}
