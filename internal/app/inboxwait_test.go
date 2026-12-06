package app_test

// The music inbox's filing when the world moves under it: the share goes
// away part-way through a filing or just after it is recorded, the album
// gets its files or the artist moves while the filing waits for the
// album's turn, the same album is in the inbox twice, a record of a file
// that is gone sits at a new name. In temp folders, against the fake
// MusicBrainz.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// F1: the share goes away part-way through a filing, and reads as "not
// there" (a mount point left empty; on Windows an unreachable share's
// ERROR_BAD_NETPATH and ERROR_PATH_NOT_FOUND are fs.ErrNotExist). The
// put-back straight after the failure takes "nothing at the new name" for
// "it never got there": the unit goes back as it was, saying nothing was
// moved, its journal dropped, with files at library names.
func TestAShareThatGoesAwayMidFilingIsNotNothingMoved(t *testing.T) {
	for _, mode := range []string{"moves", "links"} {
		t.Run(mode, func(t *testing.T) {
			w := newInboxWorld(t)
			src := w.drop(t, "Glass Weather", glassWeather())
			it := w.look(t, "Glass Weather")
			var mount func()
			placed := 0
			away := func() { // once the second file is placed, the share is gone
				if placed++; placed == 2 {
					mount = unmount(t, w)
				}
			}
			d := inbox.Disk{Link: func(from, to string) error {
				if err := os.Link(from, to); err != nil {
					return err
				}
				away()
				return nil
			}}
			if mode == "moves" {
				d = inbox.Disk{
					Link: func(string, string) error { return errors.New("links refused on this share") },
					Move: func(from, to string) error {
						if err := fsx.RenameNoReplace(from, to); err != nil {
							return err
						}
						if strings.Contains(from, "_inbox") {
							away()
						}
						return nil
					},
				}
			}
			w.svc().Disk = d
			_, err := w.svc().File(context.Background(), it.ID, inbox.Pick{})
			if mount == nil {
				t.Fatalf("set-up: the share never went away (filing: %v)", err)
			}
			st, note := unitState(t, w, it.ID)
			j := unitJournal(t, w, it.ID)
			mount() // the share is back
			w.svc().Disk = inbox.Disk{}
			lib := contents(t, filepath.Join(w.music, "The Northern Arc"))
			in := contents(t, src)
			t.Logf("filing: %v", err)
			t.Logf("unit: %s %q; journal names %d; library holds %d %v; inbox holds %d of 8; records %d",
				st, note, len(j.Placed), len(lib), fileNames(lib), len(in), len(trackRecords(t, w)))
			if len(lib) > 0 && (st != "failed" || len(j.Placed) < len(lib)) {
				t.Errorf("%d of the album's files are at library names, unrecorded, yet the unit is %s and its journal names %d of them (inbox holds %d of 8)",
					len(lib), st, len(j.Placed), len(in))
			}
			if err != nil && len(lib) > 0 && strings.Contains(err.Error()+" "+problemFix(err), "Nothing was moved") {
				t.Errorf("the answer says nothing was moved, with %d files at library names: %v", len(lib), err)
			}
			// With the share back, a start (and a look) put it right.
			w.svc().Recover(context.Background())
			lookInInbox(t, w.c)
			lib = contents(t, filepath.Join(w.music, "The Northern Arc"))
			st, note = unitState(t, w, it.ID)
			if len(lib) != 0 || len(contents(t, src)) != 8 || st == "failed" {
				t.Errorf("after a start and a look: unit %s %q; library holds %d; inbox holds %d of 8", st, note, len(lib), len(contents(t, src)))
			}
		})
	}
}

func problemFix(err error) string {
	var p *inbox.Problem
	if errors.As(err, &p) {
		return p.Fix
	}
	return ""
}

// F2: the share goes away (reading as "not there") once the filing is
// recorded, as the inbox names are being removed. A name that reads as
// gone is marked removed, so it is never tried again: the inbox keeps a
// second name of every file for good, and Undo is blocked by them.
func TestAShareAwayAfterRecordingKeepsTheRemovalsToDo(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	var mount func()
	w.svc().Disk = inbox.Disk{Remove: func(p string) error {
		if mount == nil && strings.Contains(p, "_inbox") {
			mount = unmount(t, w) // gone as the first inbox name is to be removed
		}
		return os.Remove(p)
	}}
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatalf("set-up: %v", err)
	}
	if mount == nil {
		t.Fatal("set-up: the share never went away")
	}
	mount()
	w.svc().Disk = inbox.Disk{}
	j := unitJournal(t, w, it.ID)
	marked := 0
	for _, p := range j.Placed {
		if p.Removed {
			marked++
		}
	}
	t.Logf("after the filing: %d of 8 inbox names marked removed, %d still in the inbox, originalsRemoved=%v", marked, len(contents(t, src)), j.OriginalsRemoved)
	w.svc().Recover(ctx) // the next start
	left := contents(t, src)
	j = unitJournal(t, w, it.ID)
	t.Logf("after the next start: %d still in the inbox, originalsRemoved=%v", len(left), j.OriginalsRemoved)
	if len(left) > 0 && j.OriginalsRemoved {
		t.Errorf("the journal says every inbox name was removed, yet %d of 8 are still in the inbox and are never tried again", len(left))
	}
	if _, err := w.svc().Undo(ctx, it.ID); err != nil {
		t.Errorf("and Undo is refused: %v", err)
	}
}

// heldAlbum adds the album's artist, holds the album's turn as an import
// does, starts the filing and waits until it is in line for the turn. It
// returns the album's id, the artist's id and how to let the turn go and
// get the filing's answer.
func heldAlbum(t *testing.T, w *inboxWorld, it inboxItem) (albumID, artistID int64, finish func() error) {
	t.Helper()
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "none"})
	al := albumsByTitle(w.waitArtistReady(t, ar["id"].(float64), 30*time.Second))["Glass Weather"]
	albumID, artistID = int64(al["id"].(float64)), int64(ar["id"].(float64))
	unlock := w.h.app.Items.Lock("album", albumID)
	done := make(chan error, 1)
	go func() {
		_, err := w.svc().File(context.Background(), it.ID, inbox.Pick{})
		done <- err
	}()
	waitFor(t, "the filing in line for the album's turn", 90*time.Second, func() bool { return w.h.app.Items.Waiting("album", albumID) == 1 })
	return albumID, artistID, func() error { unlock(); return <-done }
}

// F3: the album gets its files while the filing waits for its turn (an
// import ended). The filing identified it before the wait ("not in the
// library"), and files over that answer once its turn comes.
func TestAnAlbumThatGotItsFilesDuringTheWaitIsNotFiledOver(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	albumID, _, finish := heldAlbum(t, w, it)
	// The import ends: the album has its eight files now, as MP3s.
	dir := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 8; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%02d - imported.mp3", i))
		if err := os.WriteFile(p, []byte("an imported track"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := w.h.app.DB.SQL.Exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, languages_json, mediainfo_json, date_added)
			VALUES ('track', ?, ?, 17, 3, '[]', '{}', 1)`, albumID, filepath.ToSlash(p)); err != nil {
			t.Fatal(err)
		}
	}
	err := finish()
	recs := trackRecords(t, w)
	st, note := unitState(t, w, it.ID)
	t.Logf("filing: %v; unit %s %q; records %d; inbox holds %d of 8", err, st, note, len(recs), len(contents(t, src)))
	if err == nil || len(recs) != 8 {
		t.Errorf("the library had the album's 8 files when the filing's turn came, yet it was filed over them: %d records now, %d of 8 left in the inbox",
			len(recs), len(contents(t, src)))
	}
}

// F4: the artist's folder moves while the filing waits for the album's
// turn (a move holds every album's turn). The filing read the artist
// before the wait, and files into the folder they have left.
func TestAnArtistMovedDuringTheWaitIsFiledWhereTheyAreNow(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	_, artistID, finish := heldAlbum(t, w, it)
	moved := filepath.Join(w.music, "Northern Arc, The")
	if err := os.MkdirAll(moved, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := w.h.app.DB.SQL.Exec(`UPDATE artists SET path = ? WHERE id = ?`, filepath.ToSlash(moved), artistID); err != nil {
		t.Fatal(err)
	}
	err := finish()
	recs := trackRecords(t, w)
	t.Logf("filing: %v; records: %v", err, recs)
	for _, r := range recs {
		if !strings.HasPrefix(r, filepath.ToSlash(moved)+"/") {
			t.Errorf("filed outside the artist's folder as it is now (%s): %s", filepath.ToSlash(moved), r)
			break
		}
	}
}

func isWanted(t *testing.T, w *inboxWorld, title string) bool {
	t.Helper()
	for _, a := range wantedAlbumTitles(t, w.musicWorld) {
		if a == title {
			return true
		}
	}
	return false
}

// W1: an artist already in the library, with track lists, the album not
// monitored. Filing the complete album monitors it and joins its files to
// its tracks in the same transaction: it is never wanted (monitored, its
// tracks without files), which the missing search and the feeds grab
// from, even while the artist's refresh hasn't run.
func TestAnAlbumJustFiledIsNotWanted(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "none"})
	al := albumsByTitle(w.waitArtistReady(t, ar["id"].(float64), 30*time.Second))["Glass Weather"]
	if al["monitored"] != false || isWanted(t, w, "Glass Weather") {
		t.Fatalf("set-up: %v, wanted %v", al["monitored"], isWanted(t, w, "Glass Weather"))
	}
	w.svc().RefreshArtist = func(context.Context, int64) {} // queued behind others, or MusicBrainz doesn't answer it
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	var linked int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM tracks WHERE album_id = ? AND file_id IS NOT NULL`, int64(al["id"].(float64))).Scan(&linked)
	if isWanted(t, w, "Glass Weather") || linked != 8 {
		t.Errorf("the album just filed, complete, is wanted (%v): monitored, with %d of 8 tracks joined to a file", isWanted(t, w, "Glass Weather"), linked)
	}
}

// W2: the same album twice in the inbox, in two formats (a FLAC folder and
// another). Once the first is filed the library has the album, and the
// second isn't to be filed over it ("had"); but that is told by tracks
// joined to files, which the filing leaves to the queued refresh, so until
// then the second copy is filed beside the first.
func TestTheSameAlbumInAnotherFormatIsNotFiledToo(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	other := w.drop(t, "Glass Weather (other format)", glassWeather())
	entries, err := os.ReadDir(other)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".flac") {
			if err := os.Rename(filepath.Join(other, e.Name()), filepath.Join(other, strings.TrimSuffix(e.Name(), ".flac")+".ogg")); err != nil {
				t.Fatal(err)
			}
		}
	}
	a := w.look(t, "Glass Weather")
	b := inboxItems(t, w.c)["Glass Weather (other format)"]
	t.Logf("the look: %s / %s %q", a.State, b.State, b.Note)
	w.svc().RefreshArtist = func(context.Context, int64) {} // queued behind others, or MusicBrainz doesn't answer it
	ctx := context.Background()
	if _, err := w.svc().File(ctx, a.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc().File(ctx, b.ID, inbox.Pick{})
	recs := trackRecords(t, w)
	st, note := unitState(t, w, b.ID)
	t.Logf("the second filing: %v; unit %s %q; records %d", err, st, note, len(recs))
	if err == nil || len(recs) != 8 {
		t.Errorf("the library had the album (8 files, just filed), yet the second copy was filed beside it: %d records", len(recs))
	}
}

// W3: a record of a file that is gone (deleted by hand; the disk scan
// doesn't drop tracks' records) at a name the filing takes: what the
// owner is told.
func TestARecordOfAFileThatIsGoneIsSaidPlainly(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	if _, err := w.h.app.DB.SQL.Exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, languages_json, mediainfo_json, date_added)
		VALUES ('track', 999999, ?, 17, 3, '[]', '{}', 1)`, filepath.ToSlash(it.Plan.Moves[0].To)); err != nil {
		t.Fatal(err)
	}
	_, err := w.svc().File(context.Background(), it.ID, inbox.Pick{})
	st, note := unitState(t, w, it.ID)
	t.Logf("filing: %v; unit %s %q; inbox holds %d of 8", err, st, note, len(contents(t, src)))
	if err != nil && (strings.Contains(err.Error(), "UNIQUE constraint") || strings.Contains(note, "UNIQUE constraint")) {
		t.Errorf("the owner is told the database's own words: %v", err)
	}
}

// A unit left "filing" with nothing under way (a database write that
// failed part-way) is put right at the next look, not only at a restart.
func TestAFilingLeftUnfinishedIsPutRightAtTheNextLook(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := stopFilingPartWay(t, w, it)
	lookInInbox(t, w.c)
	now := contents(t, w.inbox)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back after the look", p)
		}
	}
	if st, note := unitState(t, w, it.ID); st != "sure" || !strings.Contains(note, "at this look") {
		t.Errorf("the unit: %s %q", st, note)
	}
}
