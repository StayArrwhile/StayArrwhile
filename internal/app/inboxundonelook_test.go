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
