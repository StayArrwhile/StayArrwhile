package app_test

// The music inbox's undone albums keep their marks across looks: ignored
// after an Undo, or undone while a look runs (inboxRows is in
// inboxundone_test.go).

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// As TestAnUndoneAlbumWithAFileLeftBehindIsNotFiledAgain, and the owner then does what the
// undone album's note says ("Ignore it to keep it in the inbox for good").
// The next look must leave the album in the inbox.
func TestIgnoringAnUndoneAlbumHolds(t *testing.T) {
	w := newInboxWorld(t)
	setInboxMode(t, w.c, "automatic")
	src := w.drop(t, "Glass Weather", glassWeather())
	if err := os.WriteFile(filepath.Join(src, "09 - Scratched.flac"), []byte("not audio at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	settle(t, src, w.clock.Now().Add(-2*time.Hour))
	lookInInbox(t, w.c)
	var id int64
	if err := w.h.app.DB.SQL.QueryRow(`SELECT id FROM music_inbox WHERE name = 'Glass Weather' AND state = 'filed'`).Scan(&id); err != nil {
		t.Fatalf("set-up: %v\n  %s", err, inboxRows(t, w))
	}
	w.clock.Advance(time.Hour)
	lookInInbox(t, w.c)
	ctx := context.Background()
	if _, err := w.svc().Undo(ctx, id); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if _, err := w.svc().Ignore(ctx, id, true); err != nil {
		t.Fatalf("ignore: %v", err)
	}
	t.Logf("undone, then ignored:\n  %s", inboxRows(t, w))
	w.clock.Advance(time.Hour)
	job := lookInInbox(t, w.c)
	t.Logf("the next look says %q\n  %s", job["message"], inboxRows(t, w))
	if n := len(contents(t, src)); n != 9 {
		t.Errorf("undone and ignored, yet the next look filed it: %d of 9 files left in the inbox", n)
	}
}

// The owner undoes a filed album while a look is under way (it is
// identifying another album just dropped). The undone album must stay in
// the inbox's list, unsure, and a later look must not file it again.
func TestAnUndoDuringALookHolds(t *testing.T) {
	w := newInboxWorld(t)
	setInboxMode(t, w.c, "automatic")
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	if it.State != "filed" {
		t.Fatalf("set-up: %+v", it)
	}
	w.clock.Advance(time.Hour)
	w.drop(t, "Brightwater", testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks})
	var undoErr error
	w.hookLook(func() { _, undoErr = w.svc().Undo(context.Background(), it.ID) })
	job := lookInInbox(t, w.c)
	if undoErr != nil {
		t.Fatalf("the undo during the look: %v", undoErr)
	}
	t.Logf("the look the Undo ran in says %q\n  %s", job["message"], inboxRows(t, w))
	if n := len(contents(t, src)); n != 8 {
		t.Fatalf("after the Undo %d of 8 files are in the inbox", n)
	}
	var st, note string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT state, note FROM music_inbox WHERE id = ?`, it.ID).Scan(&st, &note)
	if st != "unsure" {
		t.Errorf("the undone album after that look: state %q, note %q (empty: its row is gone, and the page no longer lists it)", st, note)
	}
	w.clock.Advance(time.Hour)
	job = lookInInbox(t, w.c)
	t.Logf("the next look says %q\n  %s", job["message"], inboxRows(t, w))
	if n := len(contents(t, src)); n != 8 {
		t.Errorf("the look after an Undo made during a look filed the album again: %d of 8 files left in the inbox", n)
	}
}

// A look while an Undo is under way leaves it alone, and the next look
// leaves it undone.
func TestALookDuringALiveUndoLeavesItAlone(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	n := 0
	var lookErr error
	w.svc().Disk = inbox.Disk{Move: func(from, to string) error {
		if err := fsx.RenameNoReplace(from, to); err != nil {
			return err
		}
		if n++; n == 3 {
			_, lookErr = w.svc().Look(ctx, nil)
		}
		return nil
	}}
	_, err := w.svc().Undo(ctx, it.ID)
	w.svc().Disk = inbox.Disk{}
	st, note := unitState(t, w, it.ID)
	var rows int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM music_inbox`).Scan(&rows)
	t.Logf("undo: %v; look: %v; unit %s %q; rows %d; records %d; inbox holds %d of 8", err, lookErr, st, note, rows, len(trackRecords(t, w)), len(contents(t, src)))
	if n < 3 || err != nil || st != "unsure" || rows != 1 || len(trackRecords(t, w)) != 0 || len(contents(t, src)) != 8 {
		t.Errorf("a look during the Undo disturbed it: %v, unit %s, %d rows, %d records, %d of 8 in the inbox", err, st, rows, len(trackRecords(t, w)), len(contents(t, src)))
	}
	// and the next look leaves it undone
	if _, err := w.svc().Look(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if st, _ := unitState(t, w, it.ID); st != "unsure" {
		t.Errorf("after the next look the undone unit is %s", st)
	}
}

// An undone album that couldn't take its folder's key back (a unit that
// failed held it) keeps its own row: a later look doesn't forget it while
// its folder is there.
func TestAnUndoneAlbumWithoutItsKeyIsKeptWhileItsFolderIs(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	j := unitJournal(t, w, it.ID)
	if _, err := w.h.app.DB.SQL.Exec(`INSERT INTO music_inbox (root_folder_id, unit_key, path, name, state, found_at, seen_at)
		SELECT root_folder_id, ?, path, name, 'failed', 1, 1 FROM music_inbox WHERE id = ?`, j.UnitKey, it.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc().Undo(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(time.Hour)
	lookInInbox(t, w.c)
	if st, _ := unitState(t, w, it.ID); st != "unsure" {
		t.Errorf("the undone album without its key, after a look: %q (gone?)\n  %s", st, inboxRows(t, w))
	}
}
