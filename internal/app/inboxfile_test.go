package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The music inbox's filing (#93): the one step that moves files. Each test
// holds one of its rules: nothing is overwritten, a whole album goes or
// none of it, the originals stay until the filing is recorded, a crash
// part-way is put back, only a complete album is monitored, only the empty
// folders that held the album go, and Undo puts it all back. In temp
// folders, against the fake MusicBrainz.

type inboxWorld struct {
	*musicWorld
	music, inbox string
}

func newInboxWorld(t *testing.T) *inboxWorld {
	t.Helper()
	w := newMusicWorldWith(t, nil, func(o *app.Options) { o.MusicInbox = true })
	setInboxMode(t, w.c, "ask")
	music := filepath.Join(w.media, "music")
	return &inboxWorld{musicWorld: w, music: music, inbox: filepath.Join(music, "_inbox")}
}

func (w *inboxWorld) drop(t *testing.T, dir string, spec testfakes.AlbumSpec) string {
	t.Helper()
	p := filepath.Join(w.inbox, dir)
	writeAlbum(t, p, testfakes.AlbumFiles(spec))
	settle(t, p, w.clock.Now().Add(-2*time.Hour))
	return p
}

// look runs a look and returns the unit called name.
func (w *inboxWorld) look(t *testing.T, name string) inboxItem {
	t.Helper()
	lookInInbox(t, w.c)
	it, ok := inboxItems(t, w.c)[name]
	if !ok {
		t.Fatalf("%s isn't in the inbox", name)
	}
	return it
}

func (w *inboxWorld) svc() *inbox.Service { return w.h.app.Inbox }

func glassWeather() testfakes.AlbumSpec {
	return testfakes.AlbumSpec{Artist: "The Northern Arc", Album: "Glass Weather", Year: 2022, Tracks: testfakes.GlassWeatherTracks}
}

// contents reads every file under dir, by its path relative to dir.
func contents(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(rel)] = string(b)
		}
		return nil
	})
	return out
}

func TestFilingAnAlbumFromTheInboxAndUndoingIt(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	if err := os.WriteFile(filepath.Join(src, ".hidden-notes"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.drop(t, filepath.Join("Pier Sessions", "Pier Sessions"), testfakes.AlbumSpec{Artist: "Lighthouse Choir", Album: "Pier Sessions",
		Tracks: testfakes.NightswimmerTracks[:2]}) // another unit: untouched by this filing
	it := w.look(t, "Glass Weather")
	if it.State != "sure" {
		t.Fatalf("Glass Weather: %+v", it)
	}
	before := contents(t, w.inbox)
	filed, err := w.svc().File(context.Background(), it.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if filed.Files != 8 || !strings.HasPrefix(filed.Summary, "Filed The Northern Arc · Glass Weather (8 tracks) from the inbox") {
		t.Errorf("filed: %+v", filed)
	}
	album := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
	got := contents(t, album)
	if len(got) != 8 || got["01 - Barometer Falling.flac"] != before["Glass Weather/01 - Barometer Falling.flac"] {
		t.Fatalf("the album folder holds %d files", len(got))
	}
	// The originals are gone; the folder that held them stays only for the
	// hidden file in it; the other unit and the inbox itself are untouched.
	left := contents(t, w.inbox)
	if left["Glass Weather/.hidden-notes"] != "keep" || len(left) != 3 {
		t.Errorf("left in the inbox: %v", fileNames(left))
	}
	// The artist follows nothing new; the album, complete, is monitored;
	// History says what moved.
	artists := inboxArtists(t, w.c)
	arc, ok := artists["The Northern Arc"]
	if !ok {
		t.Fatalf("the artist wasn't added: %v", artists)
	}
	ar := w.waitArtistReady(t, arc, 30*time.Second)
	if ar["monitorNew"] != "none" {
		t.Errorf("an artist the inbox adds follows new albums: %v", ar["monitorNew"])
	}
	waitFor(t, "the files joined to their tracks", 30*time.Second, func() bool {
		return albumsByTitle(w.artist(t, arc))["Glass Weather"]["trackFiles"] == float64(8)
	})
	als := albumsByTitle(w.artist(t, arc))
	if als["Glass Weather"]["monitored"] != true || als["Lowland Static"]["monitored"] != false {
		t.Errorf("monitored: Glass Weather %v, Lowland Static %v", als["Glass Weather"]["monitored"], als["Lowland Static"]["monitored"])
	}
	var hist struct {
		Items []map[string]any `json:"items"`
	}
	expect(t, w.c.do("GET", "/api/v1/history?itemKind=album&event=imported", nil, &hist), http.StatusOK)
	if !strings.Contains(jsonText(hist.Items), `"what":"inbox"`) || !strings.Contains(jsonText(hist.Items), "01 - Barometer Falling.flac") {
		t.Errorf("History: %s", jsonText(hist.Items))
	}
	if it := inboxItems(t, w.c)["Glass Weather"]; it.State != "filed" {
		t.Errorf("the unit: %+v", it)
	}

	// Undo puts every file back where it was, and the album unmonitored.
	note, err := w.svc().Undo(context.Background(), it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "8 files are back in the inbox") || !strings.Contains(note, "artist the filing added stays") {
		t.Errorf("undo says %q", note)
	}
	now := contents(t, w.inbox)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back as it was", p)
		}
	}
	if len(contents(t, album)) != 0 {
		t.Error("files stayed in the library after Undo")
	}
	if als := albumsByTitle(w.artist(t, arc)); als["Glass Weather"]["monitored"] != false {
		t.Errorf("after Undo the album is still monitored: %v", als["Glass Weather"])
	}
}

// inboxArtists are the library's artists, by name.
func inboxArtists(t *testing.T, c *client) map[string]float64 {
	t.Helper()
	var rows []map[string]any
	expect(t, c.do("GET", "/api/v1/music/artists", nil, &rows), http.StatusOK)
	out := map[string]float64{}
	for _, a := range rows {
		out[a["name"].(string)] = a["id"].(float64)
	}
	return out
}

func fileNames(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// A partial album is filed, but not monitored, so nothing downloads the
// rest, and it says so.
func TestFilingAPartialAlbumLeavesItUnmonitored(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Brightwater", testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks[:10]})
	it := w.look(t, "Brightwater")
	filed, err := w.svc().File(context.Background(), it.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(filed.Summary, "10 of 11 tracks, so it isn't monitored and nothing downloads") {
		t.Errorf("summary %q", filed.Summary)
	}
	bw := inboxArtists(t, w.c)["Brightwater"]
	w.waitArtistReady(t, bw, 30*time.Second)
	if al := albumsByTitle(w.artist(t, bw))["Brightwater"]; al["monitored"] != false {
		t.Errorf("a partial album is monitored: %v", al)
	}
	if wanted := wantedAlbumTitles(t, w.musicWorld); strings.Contains(strings.Join(wanted, ","), "Brightwater") {
		t.Errorf("the partial album is wanted: %v", wanted)
	}
}

// failingDisk wraps the real file work: it can refuse links, make a file
// arrive at a destination just before it is placed, or fail every way of
// placing one file (the fifth, part-way through the album).
type failingDisk struct {
	mu       sync.Mutex
	noLinks  bool
	arriveAt string // a destination a file arrives at, just before
	failTo   string // placing a file here fails, by a link or a move
	xdev     bool
}

func (f *failingDisk) disk() inbox.Disk {
	step := func(to string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.arriveAt != "" && to == f.arriveAt {
			_ = os.WriteFile(to, []byte("arrived"), 0o644)
		}
		if f.failTo != "" && to == f.failTo {
			return errors.New("the share went away")
		}
		if f.xdev {
			return &os.LinkError{Op: "link", New: to, Err: syscall.EXDEV}
		}
		return nil
	}
	return inbox.Disk{
		Link: func(from, to string) error {
			f.mu.Lock()
			no := f.noLinks
			f.mu.Unlock()
			if no {
				return errors.New("links aren't allowed on this share")
			}
			if err := step(to); err != nil {
				return err
			}
			return os.Link(from, to)
		},
		Move: func(from, to string) error {
			if strings.Contains(from, string(filepath.Separator)+"_inbox"+string(filepath.Separator)) {
				if err := step(to); err != nil {
					return err
				}
			}
			return fsx.RenameNoReplace(from, to)
		},
		Remove: os.Remove,
	}
}

// Nothing is ever filed over a file, whichever way files are placed, and a
// whole album goes or none of it: a failure part-way puts back what was
// placed and records nothing.
func TestFilingNeverOverwritesAndIsWholeOrNothing(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(f *failingDisk, dest string)
		why  string
	}{
		{"a file arrives (links)", func(f *failingDisk, dest string) { f.arriveAt = dest }, "nothing is filed over another file"},
		{"a file arrives (moves)", func(f *failingDisk, dest string) { f.noLinks, f.arriveAt = true, dest }, "nothing is filed over another file"},
		{"the fifth fails (links)", func(f *failingDisk, dest string) { f.failTo = dest }, "share went away"},
		{"the fifth fails (moves)", func(f *failingDisk, dest string) { f.noLinks, f.failTo = true, dest }, "share went away"},
		{"another disk", func(f *failingDisk, _ string) { f.xdev = true }, "different disks"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newInboxWorld(t)
			w.drop(t, "Glass Weather", glassWeather())
			it := w.look(t, "Glass Weather")
			album := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
			dest := filepath.Join(album, "05 - Fair by Morning.flac")
			fd := &failingDisk{}
			c.set(fd, dest)
			w.svc().Disk = fd.disk()
			before := contents(t, w.inbox)
			_, err := w.svc().File(context.Background(), it.ID, 0)
			if err == nil || !strings.Contains(err.Error(), c.why) {
				t.Fatalf("filing: %v, want %q", err, c.why)
			}
			if now := contents(t, w.inbox); len(now) != len(before) {
				t.Errorf("the inbox holds %d files, had %d", len(now), len(before))
			}
			lib := contents(t, album)
			if fd.arriveAt != "" {
				if len(lib) != 1 || lib["05 - Fair by Morning.flac"] != "arrived" {
					t.Errorf("the library folder: %v", fileNames(lib))
				}
			} else if _, err := os.Stat(album); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the album folder it made stayed: %v", fileNames(lib))
			}
			var n int
			_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM media_files WHERE kind = 'track'`).Scan(&n)
			if n != 0 {
				t.Errorf("%d files recorded", n)
			}
			if it := inboxItems(t, w.c)["Glass Weather"]; it.State != "sure" || !strings.Contains(it.Note, "nothing was") {
				t.Errorf("the unit: %s %q", it.State, it.Note)
			}
		})
	}
}

// A filing stopped part-way (a crash, a restart) is put back at the next
// start: the unit was "filing", so nothing of it was recorded.
func TestAFilingStoppedPartWayIsPutBack(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	before := contents(t, w.inbox)
	var plan inbox.Plan
	var planJSON string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT plan_json FROM music_inbox WHERE id = ?`, it.ID).Scan(&planJSON)
	if err := json.Unmarshal([]byte(planJSON), &plan); err != nil || len(plan.Moves) != 8 {
		t.Fatalf("plan: %v %+v", err, plan)
	}
	// Three linked, one moved, then the stop.
	for i, m := range plan.Moves[:4] {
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
	j, _ := json.Marshal(inbox.Journal{Plan: plan, PreviousState: "sure"})
	if _, err := w.h.app.DB.SQL.Exec(`UPDATE music_inbox SET state = 'filing', plan_json = ? WHERE id = ?`, string(j), it.ID); err != nil {
		t.Fatal(err)
	}
	w.svc().Recover(context.Background())
	now := contents(t, w.inbox)
	for p, b := range before {
		if now[p] != b {
			t.Errorf("%s isn't back", p)
		}
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc")); len(lib) != 0 {
		t.Errorf("left in the library: %v", fileNames(lib))
	}
	if it := inboxItems(t, w.c)["Glass Weather"]; it.State != "sure" || !strings.Contains(it.Note, "stopped part-way") {
		t.Errorf("the unit: %s %q", it.State, it.Note)
	}
}

// Loose tracks at the inbox's top are filed, and the inbox itself stays,
// empty or not.
func TestFilingLooseTracksKeepsTheInbox(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "", glassWeather())
	it := w.look(t, "The Northern Arc - Glass Weather")
	if _, err := w.svc().File(context.Background(), it.ID, 0); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(w.inbox); err != nil || !st.IsDir() {
		t.Fatalf("the inbox went: %v", err)
	}
	if left := contents(t, w.inbox); len(left) != 0 {
		t.Errorf("left in the inbox: %v", fileNames(left))
	}
}

// Filing works in the album's turn, as an import or a move does: while the
// album's files are being imported, it waits, then says so and moves
// nothing.
func TestFilingWaitsForTheAlbumsTurn(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	// The artist and the album are in the library, and an import holds the album.
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "none"})
	al := albumsByTitle(w.waitArtistReady(t, ar["id"].(float64), 30*time.Second))["Glass Weather"]
	held, release := make(chan struct{}), make(chan struct{})
	go func() { // the import, on its own goroutine
		unlock := w.h.app.Items.Lock("album", int64(al["id"].(float64)))
		close(held)
		<-release
		unlock()
	}()
	<-held
	w.svc().TurnWait = 200 * time.Millisecond
	_, err := w.svc().File(context.Background(), it.ID, 0)
	close(release)
	if err == nil || !strings.Contains(err.Error(), "being imported or moved") {
		t.Fatalf("filing during an import: %v", err)
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc")); len(lib) != 0 {
		t.Errorf("files moved without the turn: %v", fileNames(lib))
	}
	w.svc().TurnWait = 0 // the usual wait: the import lets go in a moment
	if _, err := w.svc().File(context.Background(), it.ID, 0); err != nil {
		t.Fatalf("once the turn is free: %v", err)
	}
}

// Undo moves nothing once a filed file has changed, and says which.
func TestUndoRefusesWhenAFileChanged(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	if _, err := w.svc().File(context.Background(), it.ID, 0); err != nil {
		t.Fatal(err)
	}
	album := filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")
	if err := os.WriteFile(filepath.Join(album, "03 - Isobar.flac"), []byte("re-tagged, longer now"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := contents(t, album)
	if _, err := w.svc().Undo(context.Background(), it.ID); err == nil || !strings.Contains(err.Error(), "03 - Isobar.flac has changed") {
		t.Fatalf("undo after a change: %v", err)
	}
	if after := contents(t, album); len(after) != len(before) {
		t.Errorf("undo moved files though it refused: %d of %d left", len(after), len(before))
	}
}

// Two asks to file one album at once file it once: the second finds it
// filed when its turn comes, and nothing is moved twice or put back.
func TestFilingTwiceAtOnceFilesOnce(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := w.svc().File(context.Background(), it.ID, 0)
			errs <- err
		}()
	}
	var failed []error
	for range 2 {
		if err := <-errs; err != nil {
			failed = append(failed, err)
		}
	}
	if len(failed) != 1 {
		t.Fatalf("two filings at once: %v", failed)
	}
	if lib := contents(t, filepath.Join(w.music, "The Northern Arc", "Glass Weather (2022)")); len(lib) != 8 {
		t.Errorf("the library holds %d of the 8 files", len(lib))
	}
	if it := inboxItems(t, w.c)["Glass Weather"]; it.State != "filed" {
		t.Errorf("the unit: %s %q", it.State, it.Note)
	}
}
