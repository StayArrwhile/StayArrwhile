package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The music inbox's filing and Undo when putting a file back fails too, or
// a share tells files apart badly: nothing is forgotten, and each file is
// said to be where it is. In temp folders, against the fake MusicBrainz.

func unitJournal(t *testing.T, w *inboxWorld, id int64) inbox.Journal {
	t.Helper()
	var planJSON string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT plan_json FROM music_inbox WHERE id = ?`, id).Scan(&planJSON); err != nil {
		t.Fatal(err)
	}
	var j inbox.Journal
	if err := json.Unmarshal([]byte(planJSON), &j); err != nil {
		t.Fatal(err)
	}
	return j
}

func unitsNamed(t *testing.T, w *inboxWorld, name string) int {
	t.Helper()
	var n int
	if err := w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM music_inbox WHERE name = ?`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// putBackFails is a share where links aren't allowed, a file arrives at
// third just after the second file is moved (so the filing fails), and
// moving a file back to the inbox fails.
func putBackFails(third string) inbox.Disk {
	moves := 0
	return inbox.Disk{
		Link: func(string, string) error { return errors.New("links refused on this share") },
		Move: func(from, to string) error {
			if !strings.Contains(from, "_inbox") {
				return errors.New("the share went away") // putting back fails
			}
			if moves++; moves == 2 {
				defer func() { _ = os.WriteFile(third, []byte("theirs"), 0o644) }()
			}
			return fsx.RenameNoReplace(from, to)
		},
	}
}

// A filing whose put-back fails part-way keeps what it couldn't put back in
// its journal, says where each of those files is, and is "failed", never
// "nothing was filed". A look leaves it so; the next start tries the
// put-back again.
func TestAPutBackThatFailsIsKeptAndSaysWhereEachFileIs(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	if it.Plan == nil || len(it.Plan.Moves) != 8 {
		t.Fatalf("plan: %+v", it.Plan)
	}
	before := contents(t, w.inbox)
	album := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
	third := filepath.FromSlash(it.Plan.Moves[2].To)
	failing := putBackFails(third)
	w.svc().Disk = failing
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil || !strings.Contains(err.Error(), "couldn't be put back") {
		t.Fatalf("filing: %v", err)
	}
	stuck := []string{filepath.FromSlash(it.Plan.Moves[0].To), filepath.FromSlash(it.Plan.Moves[1].To)}
	check := func(when string) {
		t.Helper()
		st, note := unitState(t, w, it.ID)
		if st != "failed" || strings.Contains(note, "nothing was") {
			t.Errorf("%s: the unit is %s %q", when, st, note)
		}
		for _, p := range stuck {
			if !strings.Contains(note, p) {
				t.Errorf("%s: the note doesn't say %s is at %s: %q", when, filepath.Base(p), p, note)
			}
		}
		if j := unitJournal(t, w, it.ID); len(j.Placed) != 2 {
			t.Errorf("%s: the journal keeps %d files, want the 2 not put back", when, len(j.Placed))
		}
		if lib := contents(t, album); len(lib) != 3 || lib[filepath.Base(third)] != "theirs" {
			t.Errorf("%s: the library folder: %v", when, fileNames(lib))
		}
		if recs := trackRecords(t, w); len(recs) != 0 {
			t.Errorf("%s: recorded: %v", when, recs)
		}
	}
	check("after the filing")

	// A look, with the share still failing: it tries the put-back again,
	// can't, and keeps the unit as it is (its files changed: two are in the
	// library), never identifying it again.
	lookInInbox(t, w.c)
	check("after a look")
	if n := unitsNamed(t, w, "Glass Weather"); n != 1 {
		t.Errorf("%d units called Glass Weather", n)
	}

	w.svc().Disk = failing
	w.svc().Recover(context.Background()) // the share is still failing
	check("after a start that couldn't put them back")

	w.svc().Disk = inbox.Disk{}
	w.svc().Recover(context.Background())
	now := contents(t, w.inbox)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back", p)
		}
	}
	if lib := contents(t, album); len(lib) != 1 || lib[filepath.Base(third)] != "theirs" {
		t.Errorf("the library folder after the start: %v", fileNames(lib))
	}
	if st, note := unitState(t, w, it.ID); st != "unsure" || !strings.Contains(note, "put back") {
		t.Errorf("the unit after the start: %s %q", st, note)
	}
}

// A file a failed filing couldn't put back, and that the library has
// recorded since (an artist's refresh takes in what is in its folders), is
// the library's: the next start leaves it there and says so.
func TestAFileRecordedSinceStaysInTheLibrary(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	w.svc().Disk = putBackFails(filepath.FromSlash(it.Plan.Moves[2].To))
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil {
		t.Fatal("filed")
	}
	kept := filepath.FromSlash(it.Plan.Moves[0].To)
	var albumID int64
	db := w.h.app.DB.SQL
	if err := db.QueryRow(`SELECT id FROM albums WHERE title = 'Glass Weather'`).Scan(&albumID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('track', ?, ?, 1, 0, 1)`,
		albumID, filepath.ToSlash(kept)); err != nil {
		t.Fatal(err)
	}
	w.svc().Disk = inbox.Disk{}
	w.svc().Recover(context.Background())
	if _, err := os.Stat(kept); err != nil {
		t.Errorf("the recorded file left the library: %v", err)
	}
	if _, err := os.Stat(filepath.FromSlash(it.Plan.Moves[1].To)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the unrecorded one stayed in the library: %v", err)
	}
	if st, note := unitState(t, w, it.ID); st != "unsure" || !strings.Contains(note, "recorded since") || !strings.Contains(note, kept) {
		t.Errorf("after the start: %s %q", st, note)
	}
}

// An Undo that fails part-way, and can't file again what it had moved
// back, says where each of those files is and is "failed", its records
// kept; the next look (or start) files them again, as they were.
func TestAnUndoThatCantBeRedoneSaysWhereEachFileIs(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	j := unitJournal(t, w, it.ID)
	back := 0
	failing := inbox.Disk{Move: func(from, to string) error {
		if strings.Contains(from, "_inbox") {
			return errors.New("the share went away") // filing again fails
		}
		if back++; back == 4 {
			return errors.New("the share went away")
		}
		return fsx.RenameNoReplace(from, to)
	}}
	w.svc().Disk = failing
	if _, err := w.svc().Undo(ctx, it.ID); err == nil || !strings.Contains(err.Error(), "couldn't go back") {
		t.Fatalf("undo: %v", err)
	}
	st, note := unitState(t, w, it.ID)
	if st != "failed" {
		t.Errorf("the unit: %s %q", st, note)
	}
	for _, p := range j.Placed[:3] {
		if !strings.Contains(note, p.From) {
			t.Errorf("the note doesn't say %s is at %s: %q", filepath.Base(p.From), p.From, note)
		}
	}
	if recs := trackRecords(t, w); len(recs) != 8 {
		t.Errorf("%d records kept, want 8", len(recs))
	}
	lookInInbox(t, w.c) // the share still failing: it stays failed, one unit
	if st, _ := unitState(t, w, it.ID); st != "failed" || unitsNamed(t, w, "Glass Weather") != 1 {
		t.Errorf("after a look: %s, %d units", st, unitsNamed(t, w, "Glass Weather"))
	}
	w.svc().Disk = inbox.Disk{}
	lookInInbox(t, w.c) // the share is back: the look puts it right
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")); len(lib) != 8 {
		t.Errorf("the library holds %d of 8", len(lib))
	}
	if left := contents(t, filepath.Join(w.inbox, "Glass Weather")); len(left) != 0 {
		t.Errorf("left in the inbox: %v", fileNames(left))
	}
	if st, note := unitState(t, w, it.ID); st != "filed" || unitsNamed(t, w, "Glass Weather") != 1 {
		t.Errorf("after the look that put it right: %s %q, %d units", st, note, unitsNamed(t, w, "Glass Weather"))
	}
	if _, err := w.svc().Undo(ctx, it.ID); err != nil {
		t.Fatalf("the Undo again: %v", err)
	}
}

// madeUpInode is a file's details on a CIFS mount without server inode
// numbers: the system can't say two names are one file (its inode numbers
// are made up), but the link count is true.
type madeUpInode struct{ os.FileInfo }

func lstatMadeUp(p string) (os.FileInfo, error) {
	fi, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	return madeUpInode{fi}, nil
}

// On a share that makes inode numbers up, a link is told to be the file
// by both names having two links, read after the link; where even that
// can't be told, the link is taken back and the file moved instead.
func TestFilingOnAShareThatMakesUpInodeNumbers(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := contents(t, filepath.Join(w.inbox, "Glass Weather"))
	w.svc().Disk = inbox.Disk{Lstat: lstatMadeUp}
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err != nil {
		t.Fatalf("filing: %v", err)
	}
	lib := contents(t, filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)"))
	if len(lib) != 8 || lib["01 - Barometer Falling.flac"] != before["01 - Barometer Falling.flac"] {
		t.Errorf("the library holds %d of 8", len(lib))
	}
	if left := contents(t, filepath.Join(w.inbox, "Glass Weather")); len(left) != 0 {
		t.Errorf("left in the inbox: %v", fileNames(left))
	}
	if recs := trackRecords(t, w); len(recs) != 8 {
		t.Errorf("%d records", len(recs))
	}
	if runtime.GOOS == "linux" { // the link counts are told there
		for _, p := range unitJournal(t, w, it.ID).Placed {
			if p.How != "link" {
				t.Errorf("%s was placed by a %s", filepath.Base(p.To), p.How)
			}
		}
	}
}

// Where a link can't be told from a copy at all, nothing is filed on
// trust: the name the link made is taken back (its size and time are the
// file's as it left) and the file is moved instead, and so are the rest.
func TestALinkThatCantBeToldFromACopyIsMovedInstead(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := contents(t, filepath.Join(w.inbox, "Glass Weather"))
	links := 0
	w.svc().Disk = inbox.Disk{Link: func(from, to string) error {
		links++
		return copyAsLink(from, to)
	}}
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err != nil {
		t.Fatalf("filing: %v", err)
	}
	lib := contents(t, filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)"))
	for name, b := range before {
		if lib[name] != b {
			t.Errorf("%s isn't in the library as it was", name)
		}
	}
	if len(lib) != 8 {
		t.Errorf("the library holds %d", len(lib))
	}
	if left := contents(t, filepath.Join(w.inbox, "Glass Weather")); len(left) != 0 {
		t.Errorf("left in the inbox: %v", fileNames(left))
	}
	if links != 1 {
		t.Errorf("%d links tried; after the first that can't be told, the rest are moved", links)
	}
	for _, p := range unitJournal(t, w, it.ID).Placed {
		if p.How != "move" {
			t.Errorf("%s was placed by a %s", filepath.Base(p.To), p.How)
		}
	}
	if recs := trackRecords(t, w); len(recs) != 8 {
		t.Errorf("%d records", len(recs))
	}
}

// A link whose answer was lost and asked again ("already exists") is told
// to be this filing's own, not a file that arrived, and the filing goes on.
func TestALinkWhoseAnswerWasLostIsTheFilingsOwn(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	dest := filepath.FromSlash(it.Plan.Moves[4].To)
	w.svc().Disk = inbox.Disk{Link: func(from, to string) error {
		if err := os.Link(from, to); err != nil {
			return err
		}
		if to == dest { // made, but the answer was lost and the ask repeated
			return &os.LinkError{Op: "link", Old: from, New: to, Err: syscall.EEXIST}
		}
		return nil
	}}
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err != nil {
		t.Fatalf("filing: %v", err)
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")); len(lib) != 8 {
		t.Errorf("the library holds %d of 8", len(lib))
	}
	if left := contents(t, filepath.Join(w.inbox, "Glass Weather")); len(left) != 0 {
		t.Errorf("left in the inbox: %v", fileNames(left))
	}
}

// lockProbe reads audio as the app does, and says whether the database's
// write lock was held while a file in the library was read.
type lockProbe struct {
	inner audio.Reader
	w     *inboxWorld
	held  atomic.Bool
}

func (p *lockProbe) Read(ctx context.Context, path string) (audio.Info, error) {
	if !p.held.Load() && strings.HasPrefix(path, p.w.music) && !strings.Contains(path, "_inbox") {
		tx, err := p.w.h.app.DB.SQL.BeginTx(ctx, nil) // BEGIN IMMEDIATE: waits out the busy time while another holds it
		if err != nil {
			p.held.Store(true)
		} else {
			_ = tx.Rollback()
		}
	}
	return p.inner.Read(ctx, path)
}

// Filing reads its files (their sizes, their audio) before it takes the
// database's write lock, never while holding it.
func TestFilingReadsNoFileWhileHoldingTheWriteLock(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	inner := w.svc().Audio
	if inner == nil {
		inner = audio.Native{}
	}
	probe := &lockProbe{inner: inner, w: w}
	w.svc().Audio = probe
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	if probe.held.Load() {
		t.Error("a file in the library was read while the filing held the database's write lock")
	}
}

// An Undo stopped between the two steps of a move back (a share where a
// move is a link, then a removal) leaves the file under both names; the
// next start files it again and takes the inbox name away, leaving no
// second name in the inbox.
func TestAnUndoStoppedHalfWayThroughAMoveLeavesNoSecondName(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	moves := 0
	w.svc().Disk = inbox.Disk{Move: func(from, to string) error {
		if moves++; moves == 4 {
			if err := os.Link(from, to); err != nil {
				t.Error(err)
			}
			panic("the power went, between the link and the removal")
		}
		return fsx.RenameNoReplace(from, to)
	}}
	func() {
		defer func() { _ = recover() }()
		_, _ = w.svc().Undo(ctx, it.ID)
	}()
	w.svc().Disk = inbox.Disk{}
	w.svc().Recover(ctx)
	if left := contents(t, filepath.Join(w.inbox, "Glass Weather")); len(left) != 0 {
		t.Errorf("left in the inbox: %v", fileNames(left))
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")); len(lib) != 8 {
		t.Errorf("the library holds %d of 8", len(lib))
	}
	if st, _ := unitState(t, w, it.ID); st != "filed" {
		t.Errorf("the unit: %s", st)
	}
}

// An Undo first finishes taking away the inbox names the filing couldn't
// remove (they are the album's own files, not something in the way); one
// that still can't go is named for what it is.
func TestUndoFinishesTheFilingsRemovalsFirst(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	before := contents(t, src)
	refuse := inbox.Disk{Remove: func(p string) error {
		if strings.Contains(p, "_inbox") {
			return errors.New("the share went away")
		}
		return os.Remove(p)
	}}
	w.svc().Disk = refuse
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	if left := contents(t, src); len(left) != 8 {
		t.Fatalf("set-up: %d inbox names", len(left))
	}
	_, err := w.svc().Undo(ctx, it.ID)
	if err == nil || strings.Contains(err.Error(), "Something is") || !strings.Contains(err.Error(), "couldn't be removed") {
		t.Errorf("undo while the inbox names still can't go: %v", err)
	}
	w.svc().Disk = inbox.Disk{}
	if _, err := w.svc().Undo(ctx, it.ID); err != nil {
		t.Fatalf("undo: %v", err)
	}
	now := contents(t, src)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back as it was", p)
		}
	}
	// The album folder the filing made goes; the artist's stays, with the
	// artist, who stays in the library.
	if _, err := os.Stat(filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the album folder the filing made stayed: %v", err)
	}
	if st, err := os.Stat(filepath.Join(w.music, "The Northern Arc")); err != nil || !st.IsDir() {
		t.Errorf("the folder of the artist who stays went: %v", err)
	}
}

// A look while an Undo is moving files back sees them as the unit being
// undone, never as an album of their own.
func TestALookDuringAnUndoMakesNoSecondUnit(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	moves := 0
	w.svc().Disk = inbox.Disk{Move: func(from, to string) error {
		if moves++; moves == 4 {
			if _, err := w.svc().Look(ctx, nil); err != nil {
				t.Error(err)
			}
		}
		return fsx.RenameNoReplace(from, to)
	}}
	if _, err := w.svc().Undo(ctx, it.ID); err != nil {
		t.Fatal(err)
	}
	if n := unitsNamed(t, w, "Glass Weather"); n != 1 {
		t.Errorf("%d units called Glass Weather", n)
	}
}

// A filing that fails after it added the album's artist says the artist
// stays.
func TestAFailedFilingSaysTheArtistItAddedStays(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	w.svc().Disk = inbox.Disk{Link: func(_, to string) error { return &os.LinkError{Op: "link", New: to, Err: syscall.EXDEV} }}
	_, err := w.svc().File(context.Background(), it.ID, inbox.Pick{})
	if err == nil {
		t.Fatal("filed across disks")
	}
	_, note := unitState(t, w, it.ID)
	for _, said := range []string{err.Error(), note} {
		if !strings.Contains(said, "The Northern Arc") || !strings.Contains(said, "stays in the library") {
			t.Errorf("it doesn't say the artist stays: %q", said)
		}
	}
}

// A file changed in the inbox while it is being filed (after its link,
// which a share made as a copy) isn't moved instead: the filing stops.
// The copy at the new name is the only copy of the file as it left, so it
// stays, and the unit says where it is.
func TestAFileChangedWhileFiledIsNotMovedInstead(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	first := filepath.FromSlash(it.Plan.Moves[0].From)
	original, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	w.svc().Disk = inbox.Disk{Link: func(from, to string) error {
		if err := copyAsLink(from, to); err != nil {
			return err
		}
		if from == first {
			return os.WriteFile(from, []byte("re-tagged meanwhile"), 0o644)
		}
		return nil
	}}
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil || !strings.Contains(err.Error(), "changed in the inbox") {
		t.Fatalf("filing: %v", err)
	}
	kept := filepath.FromSlash(it.Plan.Moves[0].To)
	if b, err := os.ReadFile(kept); err != nil || string(b) != string(original) {
		t.Errorf("the file as it left the inbox is gone from %s: %v", kept, err)
	}
	if now := contents(t, src); len(now) != 8 || now[filepath.Base(first)] != "re-tagged meanwhile" {
		t.Errorf("the inbox: %v", fileNames(now))
	}
	if st, note := unitState(t, w, it.ID); st != "failed" || !strings.Contains(note, kept) || strings.Contains(note, "nothing was") {
		t.Errorf("the unit: %s %q", st, note)
	}
}

// A filing fails after a linked file's inbox name was replaced (a safe
// save: a new file renamed over it). The library name is then the only
// name of the file as it left: it is never taken away, and the unit says
// where it is.
func TestAReplacedInboxNameNeverCostsTheOriginal(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	first := filepath.FromSlash(it.Plan.Moves[0].From)
	original, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	links := 0
	w.svc().Disk = inbox.Disk{Link: func(from, to string) error {
		if links++; links == 2 {
			tmp := first + ".part"
			if err := os.WriteFile(tmp, []byte("a newer version"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(tmp, first); err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(to, []byte("theirs"), 0o644) // and the filing fails here
		}
		return os.Link(from, to)
	}}
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil {
		t.Fatal("filed")
	}
	kept := filepath.FromSlash(it.Plan.Moves[0].To)
	if b, err := os.ReadFile(kept); err != nil || string(b) != string(original) {
		t.Errorf("the original bytes of %s aren't at %s any more: %v", filepath.Base(first), kept, err)
	}
	if st, note := unitState(t, w, it.ID); st != "failed" || !strings.Contains(note, kept) || strings.Contains(note, "nothing was") {
		t.Errorf("the unit: %s %q", st, note)
	}
	w.svc().Disk = inbox.Disk{}
	w.svc().Recover(context.Background()) // and a start doesn't take it either
	if b, err := os.ReadFile(kept); err != nil || string(b) != string(original) {
		t.Errorf("after a start, the original bytes aren't at %s: %v", kept, err)
	}
}

// Two Undos at once (a double click, two tabs) while the filing's inbox
// names weren't all removed: the second, waiting for the album's turn,
// reads the unit again and finds it undone; it never marks it filed again.
func TestTwoUndosAtOnceLeaveNoGhostFiling(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	w.svc().Disk = inbox.Disk{Remove: func(p string) error {
		if strings.Contains(p, "_inbox") {
			return errors.New("the share went away")
		}
		return os.Remove(p)
	}}
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	w.svc().Disk = inbox.Disk{}
	j := unitJournal(t, w, it.ID)
	if j.OriginalsRemoved {
		t.Fatal("set-up: the originals went")
	}
	unlock := w.h.app.Items.Lock("album", j.AlbumID)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, errs[i] = w.svc().Undo(ctx, it.ID) }()
	}
	waitFor(t, "two Undos in line", 10*time.Second, func() bool { return w.h.app.Items.Waiting("album", j.AlbumID) == 2 })
	unlock()
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Errorf("one Undo should go ahead and the other find nothing to undo: %v / %v", errs[0], errs[1])
	}
	if st, note := unitState(t, w, it.ID); st == "filed" {
		t.Errorf("after two Undos at once the unit is filed again (%q) with %d files back in the inbox", note, len(contents(t, src)))
	}
	if n := len(contents(t, src)); n != 8 {
		t.Errorf("the inbox holds %d of 8", n)
	}
	if recs := trackRecords(t, w); len(recs) != 0 {
		t.Errorf("records left: %v", recs)
	}
}

// An album whose artist MusicBrainz no longer has can't be filed, and the
// answer says so in plain words (an inbox refusal, never a bare error);
// the unit is let go as it was.
func TestAnArtistMusicBrainzNoLongerHasIsSaidPlainly(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Brightwater", testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks})
	it := w.look(t, "Brightwater")
	if it.State != "sure" {
		t.Fatalf("set-up: %+v", it)
	}
	w.mb.Remove(testfakes.ArtistMBID(2))
	_, err := w.svc().File(context.Background(), it.ID, inbox.Pick{})
	var p *inbox.Problem
	if !errors.As(err, &p) || p.Status != 404 || p.Fix == "" {
		t.Fatalf("filing: %#v", err)
	}
	if st, _ := unitState(t, w, it.ID); st == "filing" || st == "failed" {
		t.Errorf("the unit: %s", st)
	}
}

// A unit whose filing couldn't put every file back is put right at the
// next look, in its album's turn (a look that can't have the turn leaves
// it for the next).
func TestAFailedUnitIsPutRightAtTheNextLook(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := contents(t, w.inbox)
	w.svc().Disk = putBackFails(filepath.FromSlash(it.Plan.Moves[2].To))
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil {
		t.Fatal("filed")
	}
	w.svc().Disk = inbox.Disk{}
	j := unitJournal(t, w, it.ID)
	unlock := w.h.app.Items.Lock("album", j.AlbumID) // an import holds the album
	w.svc().TurnWait = 200 * time.Millisecond
	lookInInbox(t, w.c)
	if st, _ := unitState(t, w, it.ID); st != "failed" {
		t.Errorf("put right without the album's turn: %s", st)
	}
	unlock()
	lookInInbox(t, w.c)
	now := contents(t, w.inbox)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back", p)
		}
	}
	if st, note := unitState(t, w, it.ID); st == "failed" || !strings.Contains(note, "at this look") {
		t.Errorf("after the look: %s %q", st, note)
	}
}

// When a failed unit is put right, its note says what was found: a file
// already back in the inbox, one in neither place (moved or deleted), and
// how many went back. One in neither place stays in the journal the first
// time, said to be missing; only when it is missing again, with the music
// folder and the inbox there both times, is it let go.
func TestAFailedUnitsNoteSaysWhatWasFound(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	w.svc().Disk = putBackFails(filepath.FromSlash(it.Plan.Moves[2].To))
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil {
		t.Fatal("filed")
	}
	w.svc().Disk = inbox.Disk{}
	m0, m1 := it.Plan.Moves[0], it.Plan.Moves[1]
	if err := os.Rename(filepath.FromSlash(m0.To), filepath.FromSlash(m0.From)); err != nil { // the owner put it back
		t.Fatal(err)
	}
	if err := os.Remove(filepath.FromSlash(m1.To)); err != nil { // and deleted the other
		t.Fatal(err)
	}
	w.svc().Recover(context.Background())
	st, note := unitState(t, w, it.ID)
	if st != "failed" {
		t.Errorf("the first time one is missing: %s %q", st, note)
	}
	for _, said := range []string{"already back in the inbox", filepath.Base(m0.From), "neither the inbox nor", filepath.Base(m1.From)} {
		if !strings.Contains(note, said) {
			t.Errorf("the first note doesn't say %q: %q", said, note)
		}
	}
	if j := unitJournal(t, w, it.ID); len(j.Placed) != 1 {
		t.Errorf("the journal keeps %d files, want the missing one", len(j.Placed))
	}
	w.svc().Recover(context.Background())
	st, note = unitState(t, w, it.ID)
	if st == "failed" || !strings.Contains(note, "in neither place again") || !strings.Contains(note, filepath.Base(m1.From)) {
		t.Errorf("missing twice: %s %q", st, note)
	}
	if strings.Contains(note, "were put back") {
		t.Errorf("the note says files were put back: %q", note)
	}
}

// unmount stands in for a share that isn't mounted: the music folder's
// mount point is there, empty. It returns how to mount it again.
func unmount(t *testing.T, w *inboxWorld) func() {
	t.Helper()
	aside := w.music + ".unmounted"
	if err := os.Rename(w.music, aside); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(w.music, 0o755); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Remove(w.music); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(aside, w.music); err != nil {
			t.Fatal(err)
		}
	}
}

// A look while the music share isn't mounted (its mount point there,
// empty) doesn't take "not there" for "put back": a failed unit keeps its
// journal, and is put right once the share is back.
func TestAnUnmountedShareKeepsAFailedUnitsJournal(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := contents(t, w.inbox)
	w.svc().Disk = putBackFails(filepath.FromSlash(it.Plan.Moves[2].To))
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil {
		t.Fatal("set-up: the filing worked")
	}
	w.svc().Disk = inbox.Disk{}
	mount := unmount(t, w)
	lookInInbox(t, w.c)
	w.svc().Recover(context.Background())
	mount()
	if st, note := unitState(t, w, it.ID); st != "failed" || len(unitJournal(t, w, it.ID).Placed) != 2 {
		t.Fatalf("while the share was away the unit became %s %q", st, note)
	}
	lookInInbox(t, w.c)
	now := contents(t, w.inbox)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back once the share is", p)
		}
	}
	if st, _ := unitState(t, w, it.ID); st == "failed" {
		t.Error("still failed once the share is back")
	}
}

// A filing a stop left part-way, while the share isn't mounted at the
// next start, isn't taken as put back: it is kept, failed, and put right
// at the first look once the share is back.
func TestAStopPartWayWithTheShareAwayWaitsForIt(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := stopFilingPartWay(t, w, it)
	mount := unmount(t, w)
	w.svc().Recover(context.Background())
	mount()
	if st, note := unitState(t, w, it.ID); st != "failed" || len(unitJournal(t, w, it.ID).Placed) != 5 {
		t.Fatalf("after a start with the share away: %s %q", st, note)
	}
	lookInInbox(t, w.c)
	now := contents(t, w.inbox)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back", p)
		}
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc")); len(lib) != 0 {
		t.Errorf("left in the library: %v", fileNames(lib))
	}
	if st, _ := unitState(t, w, it.ID); st != "sure" {
		t.Errorf("the unit: %s", st)
	}
}

// A failed Undo's file that was retagged in the library since is where it
// belongs: putting the Undo right files the rest again and says nothing
// of "neither place".
func TestAFailedUndosFileRetaggedInTheLibraryIsWhereItBelongs(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	j := unitJournal(t, w, it.ID)
	back := 0
	w.svc().Disk = inbox.Disk{Move: func(from, to string) error {
		if strings.Contains(from, "_inbox") {
			return errors.New("the share went away")
		}
		if back++; back == 4 {
			return errors.New("the share went away")
		}
		return fsx.RenameNoReplace(from, to)
	}}
	if _, err := w.svc().Undo(ctx, it.ID); err == nil {
		t.Fatal("undone")
	}
	w.svc().Disk = inbox.Disk{}
	if err := os.WriteFile(j.Placed[6].To, []byte("retagged in the library"), 0o644); err != nil {
		t.Fatal(err)
	}
	lookInInbox(t, w.c)
	if st, note := unitState(t, w, it.ID); st != "filed" || strings.Contains(note, "neither") {
		t.Errorf("after the look: %s %q", st, note)
	}
}
