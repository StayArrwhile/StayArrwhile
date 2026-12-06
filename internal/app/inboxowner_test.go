package app_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/audio"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The music inbox in its modes: the owner's word holds. An Undo, an
// Ignore, Off and a picked match each stay as the owner left them, however
// a look or Automatic runs around them. In temp folders, against the fake
// MusicBrainz.

// hookReader reads audio as the app does, and runs hook once, at the first
// read of a file in the inbox: during a look's identifying.
type hookReader struct {
	inner audio.Reader
	once  sync.Once
	hook  func()
}

func (h *hookReader) Read(ctx context.Context, p string) (audio.Info, error) {
	if strings.Contains(p, "_inbox") {
		h.once.Do(h.hook)
	}
	return h.inner.Read(ctx, p)
}

func (w *inboxWorld) hookLook(hook func()) {
	inner := w.svc().Audio
	if inner == nil {
		inner = audio.Native{}
	}
	w.svc().Audio = &hookReader{inner: inner, hook: hook}
}

// In Automatic, an album the owner undid stays in the inbox: the next
// look doesn't file it again.
func TestAnUndoInAutomaticIsNotFiledAgain(t *testing.T) {
	w := newInboxWorld(t)
	setInboxMode(t, w.c, "automatic")
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	if it.State != "filed" {
		t.Fatalf("an automatic look: %+v", it)
	}
	if _, err := w.svc().Undo(context.Background(), it.ID); err != nil {
		t.Fatal(err)
	}
	lookInInbox(t, w.c)
	if n := len(contents(t, src)); n != 8 {
		st, note := unitState(t, w, it.ID)
		t.Errorf("the next look filed the undone album again: %d of 8 left in the inbox (%s %q)", n, st, note)
	}
	if it := inboxItems(t, w.c)["Glass Weather"]; it.State != "unsure" || !strings.Contains(it.Note, "Undone") {
		t.Errorf("after the look: %s %q", it.State, it.Note)
	}
}

// An album the owner ignores while a look is identifying it stays
// ignored: the look's verdict doesn't overwrite it, and Automatic doesn't
// file it.
func TestAnIgnoreDuringALookHolds(t *testing.T) {
	w := newInboxWorld(t)
	setInboxMode(t, w.c, "automatic")
	src := w.drop(t, "Glass Weather", glassWeather())
	var ignoreErr error
	w.hookLook(func() {
		var id int64
		if err := w.h.app.DB.SQL.QueryRow(`SELECT id FROM music_inbox WHERE name = 'Glass Weather'`).Scan(&id); err != nil {
			ignoreErr = err
			return
		}
		_, ignoreErr = w.svc().Ignore(context.Background(), id, true)
	})
	lookInInbox(t, w.c)
	if ignoreErr != nil {
		t.Fatalf("the ignore during the look: %v", ignoreErr)
	}
	if it := inboxItems(t, w.c)["Glass Weather"]; it.State != "ignored" || len(contents(t, src)) != 8 {
		t.Errorf("ignored during the look, yet now %s with %d of 8 files left in the inbox", it.State, len(contents(t, src)))
	}
}

// The owner turns the inbox Off while an Automatic look is identifying:
// nothing is filed.
func TestOffDuringAnAutomaticLookFilesNothing(t *testing.T) {
	w := newInboxWorld(t)
	setInboxMode(t, w.c, "automatic")
	src := w.drop(t, "Glass Weather", glassWeather())
	w.hookLook(func() { setInboxMode(t, w.c, "off") })
	lookInInbox(t, w.c)
	if n := len(contents(t, src)); n != 8 {
		t.Errorf("switched Off during the look, yet it filed: %d of 8 left in the inbox", n)
	}
}

func storedGuesses(t *testing.T, w *inboxWorld, id int64) []inbox.Guess {
	t.Helper()
	var gj string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT guesses_json FROM music_inbox WHERE id = ?`, id).Scan(&gj); err != nil {
		t.Fatal(err)
	}
	var gs []inbox.Guess
	if err := json.Unmarshal([]byte(gj), &gs); err != nil {
		t.Fatal(err)
	}
	return gs
}

// "File as this" files the guess the owner saw, by its release group and
// artist, whatever order MusicBrainz answers in now; one it doesn't give
// any more is refused.
func TestFileAsThisFilesTheGuessShown(t *testing.T) {
	w := newInboxWorld(t)
	w.mb.Catalog = saltmarshTwice()
	w.drop(t, "Saltmarsh - Salt Songs", testfakes.AlbumSpec{Artist: "Saltmarsh", Album: "Salt Songs", Year: 2019, Tracks: testfakes.NightswimmerTracks[:4]})
	it := w.look(t, "Saltmarsh - Salt Songs")
	if it.State != "unsure" || len(it.Guesses) < 2 {
		t.Fatalf("set-up: %+v", it)
	}
	gs := storedGuesses(t, w, it.ID)
	// A guess MusicBrainz doesn't give is refused, and nothing moves.
	var job map[string]any
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/file", it.ID),
		map[string]any{"groupMbid": testfakes.GroupMBID(999), "artistMbid": gs[1].ArtistMBID}, &job), http.StatusAccepted)
	if j := waitInboxJob(t, w.c, job); j["status"] != "failed" || !strings.Contains(fmt.Sprint(j["error"], j["message"]), "isn't a match for it now") || !strings.Contains(fmt.Sprint(j["error"], j["message"]), "Pick another of its matches") {
		t.Errorf("a guess not given now: %v", j)
	}
	// MusicBrainz answers in another order now.
	cat := w.mb.Catalog
	n := len(cat)
	cat[n-1], cat[n-2] = cat[n-2], cat[n-1]
	w.forgetMusicBrainz(t)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/file", it.ID),
		map[string]any{"groupMbid": gs[1].GroupMBID, "artistMbid": gs[1].ArtistMBID}, &job), http.StatusAccepted)
	if j := waitInboxJob(t, w.c, job); j["status"] != "done" {
		t.Fatalf("filing: %v", j)
	}
	var filed string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT a.mbid FROM artists a JOIN albums al ON al.artist_id = a.id JOIN media_files mf ON mf.item_id = al.id
		WHERE mf.kind = 'track' LIMIT 1`).Scan(&filed)
	if filed != gs[1].ArtistMBID {
		t.Errorf("the owner picked the guess of artist %s; it was filed under artist %s", gs[1].ArtistMBID, filed)
	}
}

// An ignored album isn't forgotten when one look finds its inbox missing
// (a share not mounted yet), so it isn't filed once the inbox is back.
func TestAnIgnoredAlbumSurvivesAMissingInbox(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	if _, err := w.svc().Ignore(context.Background(), it.ID, true); err != nil {
		t.Fatal(err)
	}
	setInboxMode(t, w.c, "automatic")
	aside := w.inbox + ".aside"
	if err := os.Rename(w.inbox, aside); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(time.Hour)
	lookInInbox(t, w.c) // the share isn't there
	if st, _ := unitState(t, w, it.ID); st != "ignored" {
		t.Errorf("after the look that missed the inbox: %s", st)
	}
	w.clock.Advance(time.Hour)
	if err := os.Rename(aside, w.inbox); err != nil {
		t.Fatal(err)
	}
	lookInInbox(t, w.c)
	if n := len(contents(t, src)); n != 8 {
		t.Errorf("the ignored album was filed after one look missed the inbox: %d of 8 left", n)
	}
}

// Off stops filing, by hand too (409, in plain words), but keeps Undo
// and Ignore.
func TestOffRefusesFilingButKeepsUndoAndIgnore(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	w.drop(t, "Brightwater", testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks[:10]})
	lookInInbox(t, w.c)
	items := inboxItems(t, w.c)
	gw, bw := items["Glass Weather"], items["Brightwater"]
	if _, err := w.svc().File(context.Background(), gw.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	setInboxMode(t, w.c, "off")
	var p map[string]any
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/file", bw.ID), map[string]any{}, &p), http.StatusConflict)
	if p["title"] != "The music inbox is off" || p["fix"] == nil {
		t.Errorf("filing while off: %v", p)
	}
	expect(t, w.c.do("POST", "/api/v1/music/inbox/file-sure", nil, nil), http.StatusConflict)
	if _, err := w.svc().File(context.Background(), bw.ID, inbox.Pick{}); err == nil || !strings.Contains(err.Error(), "off") {
		t.Errorf("a filing job while off: %v", err)
	}
	if lib := contents(t, filepath.Join(w.music, "Brightwater")); len(lib) != 0 {
		t.Errorf("filed while off: %v", fileNames(lib))
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/ignore", bw.ID), map[string]any{"ignore": true}, nil), http.StatusOK)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/undo", gw.ID), nil, nil), http.StatusOK)
}

// northernArcTwice: a second artist called The Northern Arc with a Glass
// Weather of the same tracks, so a fresh look-up can't tell them apart.
func northernArcTwice() []testfakes.MBArtist {
	rel := testfakes.MBRelease{ID: "00000000-0000-4000-a000-000000040101", Title: "Glass Weather", Country: "GB", Date: "2022-03-04",
		Status: "Official", Media: []testfakes.MBMedium{{Format: "Digital Media", Tracks: testfakes.GlassWeatherTracks}}}
	return append(append([]testfakes.MBArtist{}, testfakes.MusicCatalog...),
		testfakes.MBArtist{ID: testfakes.ArtistMBID(401), Name: "The Northern Arc", Sort: "Northern Arc, The", Type: "Group", Country: "CA",
			Groups: []testfakes.MBGroup{{ID: "00000000-0000-4000-8000-000000040101", Title: "Glass Weather", Primary: "Album", Date: "2022-03-04",
				Releases: []testfakes.MBRelease{rel}}}})
}

// In Automatic, a sure album that can't be filed now (a file in the way,
// or MusicBrainz no longer sure of it) isn't tried at every look: it
// waits in Needs you, saying why.
func TestASureAlbumThatCantBeFiledNeedsYou(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	w.drop(t, "Brightwater", testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks[:10]})
	lookInInbox(t, w.c)
	items := inboxItems(t, w.c)
	gw, bw := items["Glass Weather"], items["Brightwater"]
	if gw.State != "sure" || bw.State != "sure" || bw.Plan == nil {
		t.Fatalf("set-up: %s, %s", gw.State, bw.State)
	}
	// A file arrives where one of Brightwater's would go.
	in := filepath.FromSlash(bw.Plan.Moves[0].To)
	if err := os.MkdirAll(filepath.Dir(in), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in, []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	// MusicBrainz is no longer sure of Glass Weather.
	w.mb.Catalog = northernArcTwice()
	w.forgetMusicBrainz(t)
	setInboxMode(t, w.c, "automatic")
	lookInInbox(t, w.c)
	items = inboxItems(t, w.c)
	for name, why := range map[string]string{"Brightwater": "already at", "Glass Weather": "sure"} {
		if it := items[name]; it.State != "unsure" || !strings.Contains(it.Note, why) {
			t.Errorf("%s after an automatic look that couldn't file it: %s %q", name, it.State, it.Note)
		}
	}
	if needs := needsLines(t, w.c); !strings.Contains(needs, "2 albums in the music inbox need you") {
		t.Errorf("Needs you: %s", needs)
	}
	if recs := trackRecords(t, w); len(recs) != 0 {
		t.Errorf("filed: %v", recs)
	}
	n := len(w.mb.Requests())
	lookInInbox(t, w.c)
	if more := len(w.mb.Requests()) - n; more != 0 {
		t.Errorf("the next look tried them again: %d more MusicBrainz requests", more)
	}
}

// A unit whose filing failed and couldn't put every file back can't be
// ignored: its journal is how the next start finds those files.
func TestAFailedUnitCantBeIgnored(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	third := filepath.FromSlash(it.Plan.Moves[2].To)
	moves := 0
	w.svc().Disk = inbox.Disk{
		Link: func(string, string) error { return errors.New("links refused on this share") },
		Move: func(from, to string) error {
			if !strings.Contains(from, "_inbox") {
				return errors.New("the share went away")
			}
			if moves++; moves == 2 {
				defer func() { _ = os.WriteFile(third, []byte("theirs"), 0o644) }()
			}
			return fsx.RenameNoReplace(from, to)
		},
	}
	if _, err := w.svc().File(context.Background(), it.ID, inbox.Pick{}); err == nil {
		t.Fatal("filed")
	}
	if st, _ := unitState(t, w, it.ID); st != "failed" {
		t.Fatalf("set-up: %s", st)
	}
	var p map[string]any
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/music/inbox/%d/ignore", it.ID), map[string]any{"ignore": true}, &p), http.StatusConflict)
	if st, _ := unitState(t, w, it.ID); st != "failed" {
		t.Errorf("after an ignore: %s", st)
	}
	if len(unitJournal(t, w, it.ID).Placed) != 2 {
		t.Error("the journal lost the files it couldn't put back")
	}
}

// forgetMusicBrainz drops the answers the app keeps, so the next look-up
// asks the fake MusicBrainz again (after a test changes what it says).
func (w *inboxWorld) forgetMusicBrainz(t *testing.T) {
	t.Helper()
	if _, err := w.h.app.DB.SQL.Exec(`DELETE FROM metadata_cache`); err != nil {
		t.Fatal(err)
	}
}

// In Automatic, one sure album whose artist can't be added (MusicBrainz
// has removed the artist's page) waits in Needs you, saying why; it never
// stops the look, nor the other sure albums from being filed.
func TestOneAlbumThatCantBeAddedDoesntStopTheRest(t *testing.T) {
	w := newInboxWorld(t)
	setInboxMode(t, w.c, "automatic")
	w.drop(t, "Brightwater", testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks})
	gw := w.drop(t, "Glass Weather", glassWeather())
	w.mb.Remove(testfakes.ArtistMBID(2))
	job := lookInInbox(t, w.c) // fails the test unless the look is done
	if msg := fmt.Sprint(job["message"]); !strings.Contains(msg, "1 filed") {
		t.Errorf("the look says %q", msg)
	}
	if n := len(contents(t, gw)); n != 0 {
		t.Errorf("Glass Weather, sure, wasn't filed (%d files still in the inbox) because Brightwater's artist couldn't be added", n)
	}
	if bw := inboxItems(t, w.c)["Brightwater"]; bw.State != "unsure" || !strings.Contains(bw.Note, "MusicBrainz no longer has") {
		t.Errorf("Brightwater: %s %q", bw.State, bw.Note)
	}
}

// Two Undos at once leave the album undone, unsure, as one Undo does.
func TestTwoUndosAtOnceLeaveItUnsure(t *testing.T) {
	w := newInboxWorld(t)
	w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	if _, err := w.svc().File(ctx, it.ID, inbox.Pick{}); err != nil {
		t.Fatal(err)
	}
	j := unitJournal(t, w, it.ID)
	unlock := w.h.app.Items.Lock("album", j.AlbumID)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = w.svc().Undo(ctx, it.ID) }()
	}
	waitFor(t, "two Undos in line", 10*time.Second, func() bool { return w.h.app.Items.Waiting("album", j.AlbumID) == 2 })
	unlock()
	wg.Wait()
	if st, note := unitState(t, w, it.ID); st != "unsure" || !strings.Contains(note, "Ignore it to keep it in the inbox for good") {
		t.Errorf("after two Undos at once: %s %q", st, note)
	}
}
