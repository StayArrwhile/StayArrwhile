package inbox

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// A filing that finished while another ask was looking the album up is
// never undone by that ask's stale answer ("its files changed since the
// look": they did, because they were filed). Sending a unit back to be
// looked at holds only while it is still as it was read.
func TestAStaleAskNeverUndoesAFiling(t *testing.T) {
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
	if err := d.Q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateSure, Note: "sure"}); err != nil {
		t.Fatal(err)
	}
	stale, _ := d.Q.GetInboxUnit(ctx, row.ID) // read as sure
	if err := d.Q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateFiled, Note: "Filed"}); err != nil {
		t.Fatal(err)
	}
	s := &Service{DB: d, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s.again(ctx, stale, "Its files changed since the look")
	if now, _ := d.Q.GetInboxUnit(ctx, row.ID); now.State != StateFiled {
		t.Errorf("a stale ask turned a filed album into %q", now.State)
	}
	// While it is still as read, it goes back to be looked at.
	if err := d.Q.SetInboxState(ctx, dbgen.SetInboxStateParams{ID: row.ID, State: StateSure, Note: "sure"}); err != nil {
		t.Fatal(err)
	}
	fresh, _ := d.Q.GetInboxUnit(ctx, row.ID)
	s.again(ctx, fresh, "changed")
	if now, _ := d.Q.GetInboxUnit(ctx, row.ID); now.State != StateNew {
		t.Errorf("an unchanged unit: %q", now.State)
	}
}
