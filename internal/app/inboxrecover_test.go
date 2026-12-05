package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The music inbox's filing when something goes wrong part-way: a stop, a
// share that can't tell a link from a copy, a link in the inbox, a removal
// that fails, a second drop under the same name, a stop while filing.

// stopFilingPartWay leaves a filing as a stop part-way leaves one: each
// file in the journal before it is touched (as filing does), three linked,
// one moved, one noted but not touched, the unit still "filing". It
// returns the inbox as it was.
func stopFilingPartWay(t *testing.T, w *inboxWorld, it inboxItem) map[string]string {
	t.Helper()
	before := contents(t, w.inbox)
	var plan inbox.Plan
	var planJSON string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT plan_json FROM music_inbox WHERE id = ?`, it.ID).Scan(&planJSON)
	if err := json.Unmarshal([]byte(planJSON), &plan); err != nil || len(plan.Moves) != 8 {
		t.Fatalf("plan: %v %+v", err, plan)
	}
	var placed []inbox.Placed
	for i, m := range plan.Moves[:5] {
		st, err := os.Stat(m.From)
		if err != nil {
			t.Fatal(err)
		}
		placed = append(placed, inbox.Placed{From: m.From, To: m.To, Size: st.Size(), ModTime: st.ModTime().UnixNano()})
		if i == 4 {
			break
		}
		if err := os.MkdirAll(filepath.Dir(m.To), 0o755); err != nil {
			t.Fatal(err)
		}
		place := os.Link
		if i == 3 {
			place = os.Rename
		}
		if err := place(m.From, m.To); err != nil {
			t.Fatal(err)
		}
	}
	j, _ := json.Marshal(inbox.Journal{Plan: plan, PreviousState: "sure", Placing: true, Placed: placed})
	if _, err := w.h.app.DB.SQL.Exec(`UPDATE music_inbox SET state = 'filing', plan_json = ? WHERE id = ?`, string(j), it.ID); err != nil {
		t.Fatal(err)
	}
	return before
}

func unitState(t *testing.T, w *inboxWorld, id int64) (string, string) {
	t.Helper()
	var state, note string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT state, note FROM music_inbox WHERE id = ?`, id).Scan(&state, &note); err != nil {
		t.Fatal(err)
	}
	return state, note
}

func trackRecords(t *testing.T, w *inboxWorld) []string {
	t.Helper()
	rows, err := w.h.app.DB.SQL.Query(`SELECT path FROM media_files WHERE kind = 'track' ORDER BY path`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var p string
		_ = rows.Scan(&p)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// The put-right runs when the server starts, before any job, and also with
// the inbox turned off; never in a command that only opens the database
// (it may be beside a running server).
func TestAStopPartWayIsPutRightAtTheServersStartEvenWhenSwitchedOff(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := stopFilingPartWay(t, w, it)
	setInboxMode(t, w.c, "off")
	dir := w.h.dir
	w.h.shutdown()

	cfg := config.Defaults()
	cfg.ConfigDir, cfg.MediaDir = dir, filepath.Join(dir, "media")
	opened, err := app.Build(context.Background(), cfg, app.Options{Version: "test", Web: webFS, Stdout: io.Discard,
		Argon: &auth.Argon2Params{Memory: 1024, Time: 1, Threads: 1}, MusicBrainzURL: "http://127.0.0.1:9", CoverArtURL: "http://127.0.0.1:9",
		PlexTVURL: "http://127.0.0.1:9", PlexDiscoverURL: "http://127.0.0.1:9", ScheduleFirstRun: 30 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	var state string
	_ = opened.DB.SQL.QueryRow(`SELECT state FROM music_inbox WHERE id = ?`, it.ID).Scan(&state)
	opened.Close()
	if state != "filing" {
		t.Errorf("opening the database alone put it right: %s", state)
	}

	h := boot(t, dir)
	if mode := h.app.Inbox.Mode(context.Background()); mode != "off" {
		t.Fatalf("the inbox is %s", mode)
	}
	now := contents(t, w.inbox)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back", p)
		}
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc")); len(lib) != 0 {
		t.Errorf("left in the library: %v", fileNames(lib))
	}
	if err := h.app.DB.SQL.QueryRow(`SELECT state FROM music_inbox WHERE id = ?`, it.ID).Scan(&state); err != nil || state != "sure" {
		t.Errorf("the unit: %s %v", state, err)
	}
}

// copyAsLink stands in for a hard link on a share where a link's two names
// don't report the same file (CIFS without server inode numbers): the same
// bytes, size and time, but the system can't say they are one file.
func copyAsLink(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	st, err := os.Stat(from)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := out.Write(b); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(to, st.ModTime(), st.ModTime())
}

// Where a link can't be told from a copy, nothing is filed on trust: the
// filing stops at the first file, takes back the name it made (its size
// and time are the file's as it left), and leaves nothing in the library.
func TestALinkThatCantBeToldFromACopyLeavesNothingBehind(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := contents(t, w.inbox)
	w.svc().Disk = inbox.Disk{Link: copyAsLink}
	if _, err := w.svc().File(context.Background(), it.ID, 0); err == nil || !strings.Contains(err.Error(), "can't be told") {
		t.Fatalf("filing: %v", err)
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc")); len(lib) != 0 {
		t.Errorf("left in the library: %v", fileNames(lib))
	}
	if _, err := os.Stat(filepath.Join(w.music, "The Northern Arc")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the artist folder it made stayed: %v", err)
	}
	if now := contents(t, w.inbox); len(now) != len(before) {
		t.Errorf("the inbox holds %d of %d", len(now), len(before))
	}
	if recs := trackRecords(t, w); len(recs) != 0 {
		t.Errorf("recorded: %v", recs)
	}
	if st, _ := unitState(t, w, it.ID); st != "sure" {
		t.Errorf("the unit: %s", st)
	}
}

// An Undo a stop leaves part-way (some files back in the inbox, the
// records not yet removed) is put back as filed at the next start: every
// record points at a file, and the Undo can be asked for again.
func TestAnUndoStoppedPartWayIsPutRightAtTheNextStart(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, 0); err != nil {
		t.Fatal(err)
	}
	album := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
	moves := 0
	w.svc().Disk = inbox.Disk{Move: func(from, to string) error {
		if moves++; moves == 4 {
			panic("the power went")
		}
		return fsx.RenameNoReplace(from, to)
	}}
	func() {
		defer func() { _ = recover() }()
		_, _ = w.svc().Undo(ctx, it.ID)
	}()
	if st, _ := unitState(t, w, it.ID); st != "undoing" {
		t.Fatalf("after the stop: %s", st)
	}
	w.svc().Disk = inbox.Disk{}
	w.svc().Recover(ctx)
	recs := trackRecords(t, w)
	if len(recs) != 8 {
		t.Fatalf("%d records", len(recs))
	}
	for _, p := range recs {
		if _, err := os.Stat(filepath.FromSlash(p)); err != nil {
			t.Errorf("a record points at a file that isn't there: %s", filepath.Base(p))
		}
	}
	if st, note := unitState(t, w, it.ID); st != "filed" || !strings.Contains(note, "stopped part-way") {
		t.Errorf("the unit: %s %q", st, note)
	}
	if _, err := w.svc().Undo(ctx, it.ID); err != nil {
		t.Fatalf("the Undo again: %v", err)
	}
	if lib := contents(t, album); len(lib) != 0 {
		t.Errorf("left in the library: %v", fileNames(lib))
	}
	if left := contents(t, filepath.Join(w.inbox, "Glass Weather")); len(left) != 8 {
		t.Errorf("the inbox holds %d of 8", len(left))
	}
}

// A track in the inbox that is a link to a file elsewhere is listed but
// never filed: the library would get the link, not the music, and lose
// the track when the file it points to goes.
func TestALinkedTrackIsNeverFiled(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a privilege on Windows")
	}
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	elsewhere := filepath.Join(t.TempDir(), "downloads")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(src)
	var name string
	for _, e := range entries {
		if filepath.Ext(e.Name()) == ".flac" {
			name = e.Name()
			break
		}
	}
	target := filepath.Join(elsewhere, name)
	if err := os.Rename(filepath.Join(src, name), target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(src, name)); err != nil {
		t.Fatal(err)
	}
	settle(t, src, w.clock.Now().Add(-2*time.Hour))
	it := w.look(t, "Glass Weather")
	if _, err := w.svc().File(context.Background(), it.ID, 0); err == nil || !strings.Contains(err.Error(), "only ordinary files are filed") {
		t.Fatalf("filing: %v", err)
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc")); len(lib) != 0 {
		t.Errorf("filed: %v", fileNames(lib))
	}
	if st, err := os.Lstat(filepath.Join(src, name)); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link in the inbox: %v", err)
	}
}

// Inbox names that couldn't be removed after a filing was recorded are
// tried again at the next start, and only those go.
func TestOriginalsThatCouldntBeRemovedGoAtTheNextStart(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	w.svc().Disk = inbox.Disk{Remove: func(p string) error {
		if strings.Contains(p, "_inbox") {
			return errors.New("the share went away")
		}
		return os.Remove(p)
	}}
	if _, err := w.svc().File(context.Background(), it.ID, 0); err != nil {
		t.Fatal(err)
	}
	if left := contents(t, src); len(left) != 8 {
		t.Fatalf("set-up: %d inbox files", len(left))
	}
	var planJSON string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT plan_json FROM music_inbox WHERE id = ?`, it.ID).Scan(&planJSON)
	var j inbox.Journal
	if err := json.Unmarshal([]byte(planJSON), &j); err != nil || j.OriginalsRemoved {
		t.Fatalf("the journal says they went: %v", err)
	}
	w.svc().Disk = inbox.Disk{}
	w.svc().Recover(context.Background())
	if left := contents(t, src); len(left) != 0 {
		t.Errorf("after the start %d inbox names stay: %v", len(left), fileNames(left))
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")); len(lib) != 8 {
		t.Errorf("the library holds %d", len(lib))
	}
}

// An album dropped again under a filed one's name is a unit of its own:
// the filed one keeps its journal (and its Undo).
func TestAnAlbumDroppedAgainAfterItsFilingIsANewUnit(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	if _, err := w.svc().File(context.Background(), it.ID, 0); err != nil {
		t.Fatal(err)
	}
	w.drop(t, "Glass Weather", glassWeather())
	lookInInbox(t, w.c)
	rows, err := w.h.app.DB.SQL.Query(`SELECT id, state FROM music_inbox WHERE name = 'Glass Weather' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var got []string
	for rows.Next() {
		var id int64
		var state string
		_ = rows.Scan(&id, &state)
		if id == it.ID {
			state = "the filed one: " + state
		}
		got = append(got, state)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "the filed one: filed" || got[1] == "filed" {
		t.Errorf("units named Glass Weather: %v", got)
	}
}

// Undo moves nothing when a filed file's record isn't the one the filing
// made any more (removed and made again, for the same album and path).
func TestUndoRefusesWhenAFilesRecordWasReplaced(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	if _, err := w.svc().File(context.Background(), it.ID, 0); err != nil {
		t.Fatal(err)
	}
	album := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
	p := filepath.ToSlash(filepath.Join(album, "03 - Isobar.flac"))
	var item, size, qid int64
	db := w.h.app.DB.SQL
	if err := db.QueryRow(`SELECT item_id, size, quality_id FROM media_files WHERE path = ?`, p).Scan(&item, &size, &qid); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM media_files WHERE path = ?`, p); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added) VALUES ('track', ?, ?, ?, ?, 1)`, item, p, size, qid); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc().Undo(context.Background(), it.ID); err == nil || !strings.Contains(err.Error(), "isn't the record the filing made") {
		t.Fatalf("undo: %v", err)
	}
	if lib := contents(t, album); len(lib) != 8 {
		t.Errorf("undo moved files though it refused: %d of 8 left", len(lib))
	}
}

// Stopping waits for a filing under way (its files can't stop half-way),
// and files nothing new.
func TestStoppingWaitsForAFilingUnderWay(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "none"})
	al := albumsByTitle(w.waitArtistReady(t, ar["id"].(float64), 30*time.Second))["Glass Weather"]
	held, release := make(chan struct{}), make(chan struct{})
	go func() { // an import holds the album, on its own goroutine
		unlock := w.h.app.Items.Lock("album", int64(al["id"].(float64)))
		close(held)
		<-release
		unlock()
	}()
	<-held
	filed := make(chan error, 1)
	go func() {
		_, err := w.svc().File(context.Background(), it.ID, 0)
		filed <- err
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if st, _ := unitState(t, w, it.ID); st == "filing" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the filing never started")
		}
	}
	closed := make(chan struct{})
	go func() {
		w.svc().Close()
		close(closed)
	}()
	select {
	case <-closed:
		t.Fatal("stopping didn't wait for the filing under way")
	case <-time.After(300 * time.Millisecond):
	}
	close(release)
	if err := <-filed; err != nil {
		t.Fatalf("the filing under way: %v", err)
	}
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("stopping never finished")
	}
	if _, err := w.svc().File(context.Background(), it.ID, 0); err == nil || !strings.Contains(err.Error(), "stopping") {
		t.Errorf("a filing after the stop: %v", err)
	}
}

// A file that arrives at a new name before the filing places one there,
// even an exact copy (the same size and time: a second copy of the same
// rip), is never taken away when the filing is put back.
func TestAnExactCopyThatArrivesIsNeverTakenBack(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	album := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
	dest := filepath.Join(album, "05 - Fair by Morning.flac")
	w.svc().Disk = inbox.Disk{Link: func(from, to string) error {
		if to == dest {
			if err := copyAsLink(from, to); err != nil { // arrives just before
				return err
			}
		}
		return os.Link(from, to)
	}}
	if _, err := w.svc().File(context.Background(), it.ID, 0); err == nil || !strings.Contains(err.Error(), "a file arrived") {
		t.Fatalf("filing: %v", err)
	}
	if lib := contents(t, album); len(lib) != 1 || lib["05 - Fair by Morning.flac"] == "" {
		t.Errorf("the library folder: %v", fileNames(lib))
	}
}

// An Undo stopped inside a move back that had only claimed the inbox name
// leaves an empty, marked placeholder there; the next start takes it away
// with the rest of the put-right, so the inbox holds no stray.
func TestAPlaceholderAStoppedUndoLeftGoes(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, 0); err != nil {
		t.Fatal(err)
	}
	mark := time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC) // fsx's placeholder mark
	moves := 0
	w.svc().Disk = inbox.Disk{Move: func(from, to string) error {
		if moves++; moves == 4 {
			if err := os.WriteFile(to, nil, 0o644); err != nil {
				t.Error(err)
			}
			_ = os.Chtimes(to, mark, mark)
			panic("the power went, after the claim")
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
