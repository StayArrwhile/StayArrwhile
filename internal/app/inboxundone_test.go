package app_test

// The music inbox's undone, ignored and filed albums keep their marks
// whatever a look finds: an album undone with a file of its folder left
// behind, an album in the inbox twice, an ignore asked for without its
// word. In temp folders, against the fake MusicBrainz.

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

func inboxRows(t *testing.T, w *inboxWorld) string {
	t.Helper()
	rows, err := w.h.app.DB.SQL.Query(`SELECT id, unit_key, state, files, note FROM music_inbox ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id, files int64
		var key, state, note string
		if err := rows.Scan(&id, &key, &state, &files, &note); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("#%d %s [%s] %d files: %.90s", id, state, filepath.Base(key), files, note))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(out, "\n  ")
}

// In Automatic, an album is filed, but one audio file of its folder stays
// in the inbox (here: one the reader can't read; a file matching no track
// stays the same way). A later look (the disk scan asks for one twice a
// day) sees that folder again, as a unit of its own. The owner then undoes
// the filing. The next look must not file the album again.
func TestAnUndoneAlbumWithAFileLeftBehindIsNotFiledAgain(t *testing.T) {
	w := newInboxWorld(t)
	setInboxMode(t, w.c, "automatic")
	src := w.drop(t, "Glass Weather", glassWeather())
	if err := os.WriteFile(filepath.Join(src, "09 - Scratched.flac"), []byte("not audio at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	settle(t, src, w.clock.Now().Add(-2*time.Hour))

	lookInInbox(t, w.c)
	var id int64
	var state string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT id, state FROM music_inbox WHERE name = 'Glass Weather'`).Scan(&id, &state); err != nil {
		t.Fatal(err)
	}
	if state != "filed" || len(contents(t, src)) != 1 {
		t.Fatalf("set-up: the automatic look left it %s with %d files in the inbox\n  %s", state, len(contents(t, src)), inboxRows(t, w))
	}
	if _, note := unitState(t, w, id); !strings.Contains(note, "1 other file stays in its inbox folder (1 of them audio") {
		t.Errorf("the filed note doesn't say the file left is audio: %q", note)
	}
	// The next look, some hours later: the folder still holds an audio file.
	w.clock.Advance(time.Hour)
	lookInInbox(t, w.c)
	t.Logf("after the second look:\n  %s", inboxRows(t, w))

	if _, err := w.svc().Undo(context.Background(), id); err != nil {
		t.Fatalf("undo: %v", err)
	}
	if n := len(contents(t, src)); n != 9 {
		t.Fatalf("after the Undo %d of 9 files are in the inbox", n)
	}
	t.Logf("after the Undo:\n  %s", inboxRows(t, w))

	w.clock.Advance(time.Hour)
	job := lookInInbox(t, w.c)
	t.Logf("the look after the Undo says %q\n  %s", job["message"], inboxRows(t, w))
	if n := len(contents(t, src)); n != 9 {
		t.Errorf("the look after the Undo filed the undone album again: %d of 9 files left in the inbox", n)
	}
}

// The same album is in the inbox twice, in two formats (the second copy's
// files end .mp3). Automatic files the first; the library then has the
// album, so the second must wait ("in the library already"), not be filed
// beside it.
func TestTheSameAlbumTwiceIsFiledOnce(t *testing.T) {
	w := newInboxWorld(t)
	setInboxMode(t, w.c, "automatic")
	w.drop(t, "Glass Weather", glassWeather())
	second := filepath.Join(w.inbox, "Glass Weather (portable)")
	for _, f := range testfakes.AlbumFiles(glassWeather()) {
		p := filepath.Join(second, strings.TrimSuffix(f.Path, ".flac")+".mp3")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.Content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settle(t, second, w.clock.Now().Add(-2*time.Hour))

	job := lookInInbox(t, w.c)
	t.Logf("the look says %q\n  %s", job["message"], inboxRows(t, w))
	album := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
	got := contents(t, album)
	if len(got) != 8 {
		t.Errorf("the album folder holds %d files, want 8: Automatic filed a second copy of an album the library had just been given: %v", len(got), fileNames(got))
	}
}

// POST …/ignore with a body that leaves "ignore" out (the API description
// requires it) must be refused, not read as "bring it back".
func TestIgnoreWithoutItsWordIsRefused(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/ignore", it.ID), map[string]any{"ignore": true}, nil), http.StatusOK)
	res := w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/ignore", it.ID), map[string]any{}, nil)
	st, note := unitState(t, w, it.ID)
	if st != "ignored" {
		t.Errorf("an ignore call without its word answered %d and left the ignored album %s (%q)", res.StatusCode, st, note)
	}
}

// A failed album's files are out of place whatever the mode: in Off it
// still waits in Needs you.
func TestAFailedAlbumNeedsYouEvenWhenOff(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	w.svc().Disk = putBackFails(filepath.FromSlash(it.Plan.Moves[2].To))
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil {
		t.Fatal("filed")
	}
	setInboxMode(t, w.c, "off")
	if needs := needsLines(t, w.c); !strings.Contains(needs, "1 album in the music inbox needs you") {
		t.Errorf("Needs you, off, with a failed album: %s", needs)
	}
	if _, note := unitState(t, w, it.ID); !strings.Contains(note, "at its next start") {
		t.Errorf("its note promises only what Off runs? %q", note)
	}
}

// Filing an album that isn't in the inbox is refused at once, not queued.
func TestFilingAnUnknownAlbumIsRefusedAtOnce(t *testing.T) {
	w := newInboxWorld(t)
	expect(t, w.c.do("POST", "/api/v1/music/inbox/4242/file", map[string]any{}, nil), http.StatusNotFound)
}
