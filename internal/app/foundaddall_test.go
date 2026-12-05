package app_test

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Found on disk's "Add all sure matches": a music root of many artist
// folders took one Add each, and Automatic added only films and series.
// Now a section adds every sure row as one background job, one title at a
// time, each add the same as pressing Add; the rest stay listed with why.
// In temp folders, against a fake MusicBrainz.

type foundAddAllItem struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Note   string `json:"note"`
	AddAll bool   `json:"addAll"`
}

type foundAddAllList struct {
	Items  []foundAddAllItem `json:"items"`
	Adding []struct {
		Kind string         `json:"kind"`
		Job  map[string]any `json:"job"`
	} `json:"adding"`
}

func foundAddAllByName(t *testing.T, c *client) (map[string]foundAddAllItem, foundAddAllList) {
	t.Helper()
	var fl foundAddAllList
	expect(t, c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	out := map[string]foundAddAllItem{}
	for _, it := range fl.Items {
		out[it.Name] = it
	}
	return out, fl
}

// artistFolder writes an artist's folder with one album folder of tagged
// tracks.
func artistFolder(t *testing.T, root, artist, album string, tracks []testfakes.MBTrack) {
	t.Helper()
	writeAlbum(t, filepath.Join(root, artist, album), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: artist, Album: album, Year: 2020, Tracks: tracks}))
}

// startAddAll asks for a section's Add all and returns its job.
func startAddAll(t *testing.T, c *client, body map[string]any) map[string]any {
	t.Helper()
	var started struct {
		Kind string         `json:"kind"`
		Job  map[string]any `json:"job"`
	}
	expect(t, c.do("POST", "/api/v1/library/found/add-all", body, &started), http.StatusAccepted)
	if started.Kind != body["kind"] || started.Job["kind"] != "found_add_all" {
		t.Fatalf("add all: %+v", started)
	}
	return started.Job
}

func artistNames(t *testing.T, c *client) map[string]float64 {
	t.Helper()
	var rows []map[string]any
	expect(t, c.do("GET", "/api/v1/music/artists", nil, &rows), http.StatusOK)
	out := map[string]float64{}
	for _, a := range rows {
		out[a["name"].(string)] = a["id"].(float64)
	}
	return out
}

func mbAsked(w *musicWorld, term string) int {
	n := 0
	for _, r := range w.mb.Requests() {
		if strings.Contains(r.Query, url.QueryEscape(term)) || strings.Contains(r.Query, term) {
			n++
		}
	}
	return n
}

func TestFoundAddAllSureArtistFolders(t *testing.T) {
	w := newMusicWorld(t, nil)
	// Two artists called Saltmarsh: a folder of that name isn't sure.
	w.mb.Catalog = append(append([]testfakes.MBArtist{}, testfakes.MusicCatalog...),
		testfakes.MBArtist{ID: testfakes.ArtistMBID(301), Name: "Saltmarsh", Sort: "Saltmarsh", Type: "Group", Country: "GB", Groups: []testfakes.MBGroup{}},
		testfakes.MBArtist{ID: testfakes.ArtistMBID(302), Name: "Saltmarsh", Sort: "Saltmarsh", Type: "Person", Country: "NZ", Groups: []testfakes.MBGroup{}})
	music := filepath.Join(w.media, "music")
	artistFolder(t, music, "The Northern Arc", "Glass Weather", testfakes.GlassWeatherTracks)
	artistFolder(t, music, "Brightwater", "Brightwater I", testfakes.BrightwaterTracks[:6])
	artistFolder(t, music, "Moth & Lantern", "Demos", testfakes.NightswimmerTracks[:2])
	artistFolder(t, music, "Saltmarsh", "Live Tapes", testfakes.NightswimmerTracks[:3])
	artistFolder(t, music, "Unheard Of Ensemble", "Demos", testfakes.NightswimmerTracks[:2])
	// Left as they are: an album folder (its own Add), and Various Artists
	// (its compilations are added one at a time by its own Add).
	writeAlbum(t, filepath.Join(music, "2020 - Tidewater"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "The Northern Arc",
		Album: "Tidewater", Year: 2020, Tracks: testfakes.NightswimmerTracks[:8]}))
	writeAlbum(t, filepath.Join(music, "Various Artists", "Harbour Lights - Songs of the Coast"), testfakes.AlbumFiles(testfakes.AlbumSpec{
		Artist: "Various Artists", Album: "Harbour Lights: Songs of the Coast", Year: 2014, Tracks: testfakes.HarbourLightsTracks}))

	runJob(t, w.c, "disk_scan")
	found, _ := foundAddAllByName(t, w.c)
	for name, want := range map[string]bool{"The Northern Arc": true, "Brightwater": true, "Moth & Lantern": true, "Saltmarsh": true,
		"Unheard Of Ensemble": true, "2020 - Tidewater": false, "Various Artists": false} {
		if it, ok := found[name]; !ok || it.AddAll != want {
			t.Errorf("%s: addAll %v, want %v (%+v)", name, it.AddAll, want, it)
		}
	}
	before := snapshot(t, w.media)

	// A member can't start it.
	member := w.h.client()
	expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": "Sam", "username": "sam", "email": "sam@home.lan",
		"role": "member", "password": "a long local password sam"}, nil), http.StatusCreated)
	expect(t, member.do("POST", "/api/v1/auth/login", map[string]any{"username": "sam", "password": "a long local password sam"}, nil), http.StatusOK)
	expect(t, member.do("POST", "/api/v1/library/found/add-all", map[string]any{"kind": "music"}, nil), http.StatusForbidden)
	expect(t, w.c.do("POST", "/api/v1/library/found/add-all", map[string]any{"kind": "music", "monitor": "sometimes"}, nil), http.StatusUnprocessableEntity)

	w.mb.Reset()
	job := waitJob(t, w.c, startAddAll(t, w.c, map[string]any{"kind": "music"}))
	if msg := job["message"]; msg != "Added 3 of 5 artist folders · 2 not sure, left listed with why" {
		t.Errorf("summary: %v", msg)
	}
	if v := w.mb.Violations(); v != 0 {
		t.Errorf("%d requests came sooner than a second after the one before", v)
	}
	artists := artistNames(t, w.c)
	for _, name := range []string{"The Northern Arc", "Brightwater", "Moth & Lantern"} {
		if _, ok := artists[name]; !ok {
			t.Errorf("%s wasn't added: %v", name, artists)
		}
	}
	if len(artists) != 3 {
		t.Errorf("artists: %v", artists)
	}
	// Each add is the row's Add: the album folder's files recorded where
	// they are, the albums on disk followed, and History's line.
	arc := artists["The Northern Arc"]
	waitFor(t, "Glass Weather's files joined to its tracks", 30*time.Second, func() bool {
		return albumsByTitle(w.artist(t, arc))["Glass Weather"]["trackFiles"] == float64(8)
	})
	if al := albumsByTitle(w.artist(t, arc)); al["Glass Weather"]["monitored"] != true || al["Lowland Static"]["monitored"] != false {
		t.Errorf("the albums on disk followed, the rest not: %v / %v", al["Glass Weather"], al["Lowland Static"])
	}
	var hist struct {
		Items []map[string]any `json:"items"`
	}
	expect(t, w.c.do("GET", "/api/v1/history?itemKind=artist&itemId="+jsonNum(arc)+"&event=changed", nil, &hist), http.StatusOK)
	fromDisk := false
	for _, h := range hist.Items {
		d, _ := h["data"].(map[string]any)
		fromDisk = fromDisk || d["what"] == "found" && h["sourceTitle"] == "The Northern Arc"
	}
	if !fromDisk {
		t.Errorf("no History line for the add from disk: %s", jsonText(hist.Items))
	}

	found, _ = foundAddAllByName(t, w.c)
	if it := found["Saltmarsh"]; it.AddAll || !strings.HasPrefix(it.Note, "Not added: MusicBrainz has 2 artists called") || !strings.Contains(it.Note, "Match to") {
		t.Errorf("Saltmarsh: %+v", it)
	}
	if it := found["Unheard Of Ensemble"]; it.AddAll || !strings.HasPrefix(it.Note, "Not added: MusicBrainz has no artist called") {
		t.Errorf("Unheard Of Ensemble: %+v", it)
	}
	for _, name := range []string{"2020 - Tidewater", "Various Artists"} {
		if it, ok := found[name]; !ok || it.AddAll || strings.HasPrefix(it.Note, "Not added") {
			t.Errorf("%s should stay listed as it was: %+v", name, it)
		}
	}
	if after := snapshot(t, w.media); after != before {
		t.Fatalf("Add all wrote to the media folders:\nbefore %s\nafter  %s", before, after)
	}

	// Automatic adds sure artist folders by itself, and doesn't look the
	// unsure ones up again at every scan.
	var mm map[string]any
	expect(t, w.c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
	st := mm["settings"].(map[string]any)
	st["foundOnDisk"] = "automatic"
	expect(t, w.c.do("PUT", "/api/v1/settings/media-management", st, nil), http.StatusOK)
	writeAlbum(t, filepath.Join(music, "The Northern Line Band", "Bandstand"), testfakes.AlbumFiles(testfakes.AlbumSpec{
		Artist: "The Northern Line Band", Album: "Bandstand", Year: 2019, Tracks: testfakes.NightswimmerTracks[:2]}))
	asked := mbAsked(w, "Saltmarsh") + mbAsked(w, "Unheard")
	if asked < 2 {
		t.Fatalf("the unsure folders were looked up %d times, want once each", asked)
	}
	runJob(t, w.c, "disk_scan")
	waitFor(t, "Automatic's add of The Northern Line Band", 30*time.Second, func() bool {
		_, fl := foundAddAllByName(t, w.c)
		_, ok := artistNames(t, w.c)["The Northern Line Band"]
		return ok && len(fl.Adding) == 0
	})
	if n := mbAsked(w, "Saltmarsh") + mbAsked(w, "Unheard"); n != asked {
		t.Errorf("the unsure folders were looked up again (%d more requests)", n-asked)
	}
	found, _ = foundAddAllByName(t, w.c)
	if it := found["Saltmarsh"]; !strings.HasPrefix(it.Note, "Not added:") {
		t.Errorf("a scan dropped why Saltmarsh wasn't added: %+v", it)
	}
}

// gatedMB holds the fake MusicBrainz's answers to requests naming hold,
// until released, so a test can act while an add is in hand.
type gatedMB struct {
	mu      sync.Mutex
	target  *url.URL
	hold    string
	held    chan struct{}
	release chan struct{}
}

func (g *gatedMB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	target, hold := g.target, g.hold
	g.mu.Unlock()
	if hold != "" && strings.Contains(r.URL.RawQuery, url.QueryEscape(hold)) {
		select {
		case g.held <- struct{}{}:
		default:
		}
		<-g.release
	}
	httputil.NewSingleHostReverseProxy(target).ServeHTTP(w, r)
}

// TestFoundAddAllStopsBetweenTitles: a stop asked for while an artist is
// being added finishes that artist (never half an add), then stops; the
// rest stay listed, untried.
func TestFoundAddAllStopsBetweenTitles(t *testing.T) {
	gate := &gatedMB{held: make(chan struct{}, 1), release: make(chan struct{})}
	front := httptest.NewServer(gate)
	t.Cleanup(front.Close)
	w := newMusicWorldWith(t, nil, func(o *app.Options) { o.MusicBrainzURL = front.URL })
	gate.mu.Lock()
	gate.target, _ = url.Parse(w.mb.URL)
	gate.hold = "Moth"
	gate.mu.Unlock()
	music := filepath.Join(w.media, "music")
	artistFolder(t, music, "Brightwater", "Brightwater I", testfakes.BrightwaterTracks[:6])
	artistFolder(t, music, "Moth & Lantern", "Demos", testfakes.NightswimmerTracks[:2])
	artistFolder(t, music, "The Northern Arc", "Glass Weather", testfakes.GlassWeatherTracks)
	artistFolder(t, music, "The Northern Line Band", "Bandstand", testfakes.NightswimmerTracks[:2])
	runJob(t, w.c, "disk_scan")

	job := startAddAll(t, w.c, map[string]any{"kind": "music", "monitor": "none"})
	select {
	case <-gate.held: // Moth & Lantern, the second, is in hand
	case <-time.After(30 * time.Second):
		t.Fatal("the second artist was never looked up")
	}
	expect(t, w.c.do("POST", "/api/v1/system/jobs/"+jsonNum(job["id"].(float64))+"/cancel", nil, nil), http.StatusNoContent)
	gate.mu.Lock()
	gate.hold = ""
	gate.mu.Unlock()
	close(gate.release)
	job = waitJob(t, w.c, job)
	if msg := job["message"]; msg != "Stopped: added 2 of 4 artist folders; the rest stay listed" {
		t.Errorf("stopped: %v", msg)
	}
	artists := artistNames(t, w.c)
	if _, ok := artists["Moth & Lantern"]; !ok || len(artists) != 2 {
		t.Errorf("the artist in hand is finished, nothing after it: %v", artists)
	}
	found, fl := foundAddAllByName(t, w.c)
	for _, name := range []string{"The Northern Arc", "The Northern Line Band"} {
		if it, ok := found[name]; !ok || !it.AddAll || it.Note != "" {
			t.Errorf("%s should stay listed, untried: %+v", name, it)
		}
	}
	if len(fl.Adding) != 0 {
		t.Errorf("still adding: %+v", fl.Adding)
	}
}
