package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The music inbox (#93), its first part: a look reads each music root's
// _inbox, identifies every album there by its tags and MusicBrainz, and
// plans where each file would go. It moves nothing. In temp folders,
// against the fake MusicBrainz.

type inboxItem struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	State   string `json:"state"`
	Note    string `json:"note"`
	Loose   bool   `json:"loose"`
	Guesses []struct {
		Artist      string `json:"artist"`
		Album       string `json:"album"`
		Confidence  int    `json:"confidence"`
		Clears      bool   `json:"clears"`
		Compilation bool   `json:"compilation"`
		Why         string `json:"why"`
	} `json:"guesses"`
	Plan *struct {
		ArtistFolder string `json:"artistFolder"`
		NewArtist    bool   `json:"newArtist"`
		Moves        []struct {
			From string `json:"from"`
			To   string `json:"to"`
		} `json:"moves"`
		Tracks   int      `json:"tracks"`
		Complete bool     `json:"complete"`
		Problems []string `json:"problems"`
	} `json:"plan"`
}

func inboxItems(t *testing.T, c *client) map[string]inboxItem {
	t.Helper()
	var l struct {
		Items []inboxItem `json:"items"`
	}
	expect(t, c.do("GET", "/api/v1/music/inbox", nil, &l), http.StatusOK)
	out := map[string]inboxItem{}
	for _, it := range l.Items {
		out[it.Name] = it
	}
	return out
}

// setInboxMode sets the music inbox's mode (off, ask, automatic).
func setInboxMode(t *testing.T, c *client, mode string) {
	t.Helper()
	var mm map[string]any
	expect(t, c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
	st := mm["settings"].(map[string]any)
	st["musicInbox"] = mode
	expect(t, c.do("PUT", "/api/v1/settings/media-management", st, nil), http.StatusOK)
}

// lookInInbox runs a look and waits for it: MusicBrainz's one request a
// second sets its pace.
func lookInInbox(t *testing.T, c *client) map[string]any {
	t.Helper()
	var job map[string]any
	expect(t, c.do("POST", "/api/v1/music/inbox/look", nil, &job), http.StatusAccepted)
	id := jsonNum(job["id"].(float64))
	waitFor(t, "the look", 120*time.Second, func() bool {
		c.do("GET", "/api/v1/system/jobs/"+id, nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	if job["status"] != "done" {
		t.Fatalf("the look: %v", job)
	}
	return job
}

// settle dates a folder's files at when, so the look treats them as left
// alone (or, at the clock's now, as still being written).
func settle(t *testing.T, dir string, when time.Time) {
	t.Helper()
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			if err := os.Chtimes(p, when, when); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	})
}

// saltmarshTwice: two artists called Saltmarsh, each with an album called
// Salt Songs of the same tracks, so a folder of it can't be told apart.
func saltmarshTwice() []testfakes.MBArtist {
	rel := func(n int) testfakes.MBRelease {
		return testfakes.MBRelease{ID: fmt.Sprintf("00000000-0000-4000-a000-%012d", n), Title: "Salt Songs", Country: "GB", Date: "2019-05-03",
			Status: "Official", Media: []testfakes.MBMedium{{Format: "Digital Media", Tracks: testfakes.NightswimmerTracks[:4]}}}
	}
	group := func(n int) testfakes.MBGroup {
		return testfakes.MBGroup{ID: fmt.Sprintf("00000000-0000-4000-8000-%012d", n), Title: "Salt Songs", Primary: "Album", Date: "2019-05-03",
			Releases: []testfakes.MBRelease{rel(n)}}
	}
	return append(append([]testfakes.MBArtist{}, testfakes.MusicCatalog...),
		testfakes.MBArtist{ID: testfakes.ArtistMBID(301), Name: "Saltmarsh", Sort: "Saltmarsh", Type: "Group", Country: "GB", Groups: []testfakes.MBGroup{group(30101)}},
		testfakes.MBArtist{ID: testfakes.ArtistMBID(302), Name: "Saltmarsh", Sort: "Saltmarsh", Type: "Person", Country: "NZ", Groups: []testfakes.MBGroup{group(30201)}})
}

func TestMusicInboxLooksAndPlansWithoutMovingAnything(t *testing.T) {
	w := newMusicWorld(t, nil)
	w.mb.Catalog = saltmarshTwice()
	setInboxMode(t, w.c, "ask")
	music := filepath.Join(w.media, "music")
	inbox := filepath.Join(music, "_inbox")
	album := func(dir string, spec testfakes.AlbumSpec) {
		writeAlbum(t, filepath.Join(inbox, dir), testfakes.AlbumFiles(spec))
	}
	// Sure: all eight tracks, tagged.
	album("Glass Weather", testfakes.AlbumSpec{Artist: "The Northern Arc", Album: "Glass Weather", Year: 2022, Tracks: testfakes.GlassWeatherTracks})
	// Sure but partial (10 of 11), in an Artist/Album folder.
	album(filepath.Join("Brightwater", "Brightwater"), testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026,
		Tracks: testfakes.BrightwaterTracks[:10]})
	// A compilation: looked up as one, never Various Artists' catalogue.
	album("Harbour Lights - Songs of the Coast", testfakes.AlbumSpec{Artist: "Various Artists", Album: "Harbour Lights: Songs of the Coast",
		Year: 2014, Tracks: testfakes.HarbourLightsTracks})
	// Unsure: two artists of that name have it.
	album("Saltmarsh - Salt Songs", testfakes.AlbumSpec{Artist: "Saltmarsh", Album: "Salt Songs", Year: 2019, Tracks: testfakes.NightswimmerTracks[:4]})
	// No idea: loose tracks with no tags.
	for i := 1; i <= 2; i++ {
		writeFile(t, filepath.Join(inbox, fmt.Sprintf("track%02d.flac", i)), 0)
		if err := os.WriteFile(filepath.Join(inbox, fmt.Sprintf("track%02d.flac", i)),
			testfakes.FLAC(testfakes.FLACSpec{DurationMs: 180_000}), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settle(t, inbox, w.clock.Now().Add(-2*time.Hour))
	// Still being written: changed just now.
	album("Moth & Lantern", testfakes.AlbumSpec{Artist: "Moth & Lantern", Album: "Moth & Lantern", Year: 2026, Tracks: testfakes.NightswimmerTracks[:3]})
	settle(t, filepath.Join(inbox, "Moth & Lantern"), w.clock.Now())
	before := snapshot(t, w.media)

	job := lookInInbox(t, w.c)
	if msg, _ := job["message"].(string); !strings.HasPrefix(msg, "6 albums in the inbox · 5 looked up") {
		t.Errorf("the look says %q", msg)
	}
	if after := snapshot(t, w.media); after != before {
		t.Fatalf("a look wrote to the media folders:\nbefore %s\nafter  %s", before, after)
	}
	if v := w.mb.Violations(); v != 0 {
		t.Errorf("%d MusicBrainz requests came sooner than a second after the one before", v)
	}
	items := inboxItems(t, w.c)

	gw := items["Glass Weather"]
	if gw.State != "sure" || gw.Plan == nil || len(gw.Plan.Moves) != 8 || !gw.Plan.Complete || !gw.Plan.NewArtist || len(gw.Plan.Problems) != 0 {
		t.Fatalf("Glass Weather: %+v", gw)
	}
	want := filepath.Join(music, "The Northern Arc", "Glass Weather (2022)", "01 - Barometer Falling.flac")
	if got := gw.Plan.Moves[0].To; filepath.Clean(got) != want {
		t.Errorf("the first track goes to %s, want %s", got, want)
	}
	bw := items["Brightwater"]
	if bw.State != "sure" || bw.Plan == nil || len(bw.Plan.Moves) != 10 || bw.Plan.Tracks != 11 || bw.Plan.Complete {
		t.Errorf("Brightwater, 10 of 11: %+v", bw)
	}
	if hl := items["Harbour Lights - Songs of the Coast"]; hl.State != "sure" || len(hl.Guesses) == 0 || !hl.Guesses[0].Compilation ||
		hl.Plan == nil || filepath.Base(hl.Plan.ArtistFolder) != "Various Artists" {
		t.Errorf("the compilation: %+v", hl)
	}
	if w.mb.VABrowses() != 0 {
		t.Errorf("Various Artists' catalogue was read whole %d times", w.mb.VABrowses())
	}
	sm := items["Saltmarsh - Salt Songs"]
	if sm.State != "unsure" || len(sm.Guesses) != 2 || !strings.Contains(sm.Note, "2 artists called Saltmarsh") {
		t.Errorf("two artists of one name: %+v", sm)
	}
	if lo := items["Loose tracks whose tags don't name their album"]; lo.State != "unknown" || !lo.Loose || !strings.Contains(lo.Note, "Neither its tags") {
		t.Errorf("untagged loose tracks: %+v", lo)
	}
	if ml := items["Moth & Lantern"]; ml.State != "waiting" || !strings.Contains(ml.Note, "Still being written") {
		t.Errorf("being written: %+v", ml)
	}

	// Looked at again with nothing changed: MusicBrainz isn't asked again.
	n := len(w.mb.Requests())
	lookInInbox(t, w.c)
	if more := len(w.mb.Requests()) - n; more != 0 {
		t.Errorf("an unchanged inbox asked MusicBrainz %d more times", more)
	}
	if after := snapshot(t, w.media); after != before {
		t.Fatal("the second look wrote to the media folders")
	}
}

// Off until the owner turns it on: the page answers, saying so, and reads
// nothing; a member is refused.
func TestMusicInboxIsOffUntilTurnedOn(t *testing.T) {
	w := newMusicWorld(t, nil)
	writeAlbum(t, filepath.Join(w.media, "music", "_inbox", "Glass Weather"), testfakes.AlbumFiles(glassWeather()))
	var list struct {
		Mode  string
		Items []map[string]any
	}
	expect(t, w.c.do("GET", "/api/v1/music/inbox", nil, &list), http.StatusOK)
	if list.Mode != "off" || len(list.Items) != 0 {
		t.Errorf("by default: %+v", list)
	}
	if job := lookInInbox(t, w.c); job["message"] != "The music inbox is off (Files and naming)" {
		t.Errorf("a look while off: %v", job["message"])
	}
	expect(t, w.c.do("GET", "/api/v1/music/inbox", nil, &list), http.StatusOK)
	if len(list.Items) != 0 {
		t.Errorf("a look while off read %d", len(list.Items))
	}
	member := w.h.client()
	expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": "Sam", "username": "sam", "email": "sam@home.lan",
		"role": "member", "password": "a long local password sam"}, nil), http.StatusCreated)
	expect(t, member.do("POST", "/api/v1/auth/login", map[string]any{"username": "sam", "password": "a long local password sam"}, nil), http.StatusOK)
	expect(t, member.do("GET", "/api/v1/music/inbox", nil, nil), http.StatusForbidden)
}
