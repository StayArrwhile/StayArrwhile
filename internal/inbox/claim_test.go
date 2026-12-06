package inbox

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// One filing of a unit at a time, and only of the files the look read: the
// claim holds only for a unit that is a match to file, with the look's
// stamp. A stale ask (read before another filing finished) finds nothing to
// claim, so it never undoes that filing; letting a claim go holds only
// while the unit is still "filing". An Undo is claimed the same way.
func TestOneFilingOrUndoOfAUnitAtATime(t *testing.T) {
	d := dbtest.Open(t)
	ctx := context.Background()
	if _, err := d.SQL.Exec(`INSERT INTO root_folders (id, path, kind, created_at) VALUES (1, '/media/music', 'music', 1)`); err != nil {
		t.Fatal(err)
	}
	row, err := d.Q.UpsertInboxUnit(ctx, dbgen.UpsertInboxUnitParams{RootFolderID: 1, UnitKey: "/media/music/_inbox/A", Path: "/media/music/_inbox/A",
		Name: "A", Files: 2, Size: 10, Stamp: "s1", Now: 1})
	if err != nil {
		t.Fatal(err)
	}
	state := func() string {
		t.Helper()
		now, err := d.Q.GetInboxUnit(ctx, row.ID)
		if err != nil {
			t.Fatal(err)
		}
		return now.State
	}
	claim := func(stamp string) int64 {
		t.Helper()
		n, err := d.Q.ClaimInboxFiling(ctx, dbgen.ClaimInboxFilingParams{ID: row.ID, Stamp: stamp, Note: "Being filed"})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if claim("s1") != 0 {
		t.Error("a new unit, not looked at, was claimed")
	}
	if err := d.Q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateSure, Note: "sure"}); err != nil {
		t.Fatal(err)
	}
	stale, _ := d.Q.GetInboxUnit(ctx, row.ID) // read as sure
	if claim("s0") != 0 {
		t.Error("claimed with a stamp that isn't the look's")
	}
	if claim("s1") != 1 || state() != StateFiling {
		t.Fatalf("the first claim: %s", state())
	}
	if claim("s1") != 0 {
		t.Error("claimed twice")
	}
	s := &Service{DB: d, Clock: clock.Real{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := d.Q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateFiled, Note: "Filed"}); err != nil {
		t.Fatal(err)
	}
	s.unclaim(ctx, stale, StateNew, "Its files changed since the look")
	if state() != StateFiled {
		t.Errorf("a stale ask turned a filed album into %q", state())
	}
	undo := func() int64 {
		t.Helper()
		n, err := d.Q.ClaimInboxUndo(ctx, dbgen.ClaimInboxUndoParams{ID: row.ID, Note: "Being undone"})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if undo() != 1 || state() != StateUndoing || undo() != 0 {
		t.Errorf("Undo's claim: %s", state())
	}
	// While it is still "filing", letting it go works.
	if err := d.Q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateSure, Note: "sure"}); err != nil {
		t.Fatal(err)
	}
	if claim("s1") != 1 {
		t.Fatal("claim again")
	}
	s.unclaim(ctx, stale, StateNew, "changed")
	if state() != StateNew {
		t.Errorf("an unchanged claim let go: %q", state())
	}
}

// A filed unit gives its key up, so an album dropped again under the same
// name is a unit of its own; an Undo takes the key back only while it is
// free.
func TestAFiledUnitGivesItsKeyUp(t *testing.T) {
	d := dbtest.Open(t)
	ctx := context.Background()
	if _, err := d.SQL.Exec(`INSERT INTO root_folders (id, path, kind, created_at) VALUES (1, '/media/music', 'music', 1)`); err != nil {
		t.Fatal(err)
	}
	key := "/media/music/_inbox/A"
	up := func() dbgen.MusicInbox {
		t.Helper()
		row, err := d.Q.UpsertInboxUnit(ctx, dbgen.UpsertInboxUnitParams{RootFolderID: 1, UnitKey: key, Path: key, Name: "A", Files: 2, Size: 10, Stamp: "s1", Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	filed := up()
	if err := d.Q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: filed.ID, State: StateFiled, Note: "Filed"}); err != nil {
		t.Fatal(err)
	}
	if n, err := d.Q.SetInboxUnitKey(ctx, dbgen.SetInboxUnitKeyParams{ID: filed.ID, UnitKey: filedKey(filed.ID, key)}); err != nil || n != 1 {
		t.Fatalf("give the key up: %d %v", n, err)
	}
	again := up()
	if again.ID == filed.ID || again.State != StateNew {
		t.Fatalf("the album dropped again is %+v", again)
	}
	if n, _ := d.Q.SetInboxUnitKey(ctx, dbgen.SetInboxUnitKeyParams{ID: filed.ID, UnitKey: key}); n != 0 {
		t.Error("an Undo took a key another unit has")
	}
	if _, err := d.SQL.Exec(`DELETE FROM music_inbox WHERE id = ?`, again.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := d.Q.SetInboxUnitKey(ctx, dbgen.SetInboxUnitKeyParams{ID: filed.ID, UnitKey: key}); n != 1 {
		t.Error("an Undo didn't take its free key back")
	}
}
