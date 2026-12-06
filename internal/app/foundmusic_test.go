package app_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 105: Found on disk listed an artist folder no artist
// owns but couldn't add it, and adding the artist from Music didn't link
// the files already there. Now Add matches the artist on MusicBrainz, adds
// it with its folder where it is, records each album folder's audio files
// against its album, and the refresh picks the edition they fit (item 93)
// and joins them to its tracks. Nothing on disk is written. In temp folders.

// writeAlbum writes an album's synthetic FLAC files into dir.
func writeAlbum(t *testing.T, dir string, files []testfakes.TorrentFile) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, f.Content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func foundByName(t *testing.T, c *client) map[string]foundItem {
	t.Helper()
	var fl foundList
	expect(t, c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	out := map[string]foundItem{}
	for _, it := range fl.Items {
		out[it.Name] = it
	}
	return out
}

type foundItem = struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Path        string `json:"path"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Loose       bool   `json:"loose"`
	Title       string `json:"title"`
	Note        string `json:"note"`
	MatchTmdbID int64  `json:"matchTmdbId"`
	Confidence  int64  `json:"confidence"`
	CanAdd      bool   `json:"canAdd"`
}

func TestFoundArtistFolder(t *testing.T) {
	w := newMusicWorld(t, nil)
	music := filepath.Join(w.media, "music")
	arc := filepath.Join(music, "The Northern Arc")
	// Glass Weather with the deluxe edition's two extra tracks: 10 files
	// fit only the deluxe edition (the standard ones have 8).
	deluxe := append(append([]testfakes.MBTrack{}, testfakes.GlassWeatherTracks...),
		testfakes.MBTrack{Title: "Pressure Drop", Len: "4:09"}, testfakes.MBTrack{Title: "Barometer Falling (demo)", Len: "3:55"})
	writeAlbum(t, filepath.Join(arc, "Glass Weather (2022) [FLAC]"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "The Northern Arc",
		Album: "Glass Weather", Year: 2023, Tracks: deluxe}))
	writeAlbum(t, filepath.Join(arc, "2020 - Tidewater"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "The Northern Arc",
		Album: "Tidewater", Year: 2020, Tracks: testfakes.NightswimmerTracks[:8]}))
	writeAlbum(t, filepath.Join(arc, "Pier Hall soundcheck"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "The Northern Arc",
		Album: "Soundcheck", Year: 2024, Tracks: testfakes.NightswimmerTracks[:1]})) // no such album
	writeFile(t, filepath.Join(arc, "cover.jpg"), 100)
	// A folder named for nobody MusicBrainz knows.
	writeAlbum(t, filepath.Join(music, "Unheard Of Ensemble", "Demos"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Unheard Of Ensemble",
		Album: "Demos", Year: 2021, Tracks: testfakes.NightswimmerTracks[:2]}))
	// The music inbox's folder: the inbox files what's in it, not Found on disk.
	writeAlbum(t, filepath.Join(music, "_inbox", "Pier Sessions"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Lighthouse Choir",
		Album: "Pier Sessions", Year: 2021, Tracks: testfakes.NightswimmerTracks[:2]}))

	runJob(t, w.c, "disk_scan")
	found := foundByName(t, w.c)
	for name := range found {
		if strings.Contains(name, "inbox") || strings.Contains(name, "Pier Sessions") {
			t.Errorf("Found on disk lists the music inbox's %s", name)
		}
	}
	it, ok := found["The Northern Arc"]
	if !ok || it.Kind != "music" || !it.CanAdd {
		t.Fatalf("the artist folder: %+v (all: %+v)", it, found)
	}
	before := snapshot(t, w.media)

	// No artist by that name: the owner picks one.
	odd := found["Unheard Of Ensemble"]
	var prob map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(odd.ID))+"/add", map[string]any{}, &prob), http.StatusUnprocessableEntity)
	if prob["title"] != "Pick the artist" || !strings.Contains(jsonText(prob), "Match to") {
		t.Errorf("an unknown artist: %v", prob)
	}

	var added map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(it.ID))+"/add", map[string]any{}, &added), http.StatusOK)
	if added["kind"] != "artist" || added["title"] != "The Northern Arc" || added["linked"] != float64(18) || added["unlinked"] != float64(1) {
		t.Fatalf("add: %v", added)
	}
	if s, _ := added["summary"].(string); !strings.Contains(s, "2 album folders matched (18 files)") || !strings.Contains(s, "1 folder didn't match an album") {
		t.Errorf("summary %q", s)
	}
	ar := w.waitArtistReady(t, added["id"].(float64), 30*time.Second)
	if p, _ := ar["path"].(string); filepath.Clean(filepath.FromSlash(p)) != filepath.Clean(arc) {
		t.Errorf("the artist's folder is %v, want %s (where the files are)", ar["path"], arc)
	}
	albums := albumsByTitle(ar)
	waitFor(t, "the files joined to their tracks", 20*time.Second, func() bool {
		albums = albumsByTitle(w.artist(t, added["id"].(float64)))
		return albums["Glass Weather"]["trackFiles"] == float64(10) && albums["Tidewater"]["trackFiles"] == float64(8)
	})
	gw := albums["Glass Weather"]
	if gw["tracks"] != float64(10) || gw["state"] != "ondisk" || gw["monitored"] != true {
		t.Errorf("Glass Weather: the deluxe edition (10 tracks), on disk and monitored; got %v", gw)
	}
	if tw := albums["Tidewater"]; tw["monitored"] != true {
		t.Errorf("Tidewater: %v", tw)
	}
	// "existing": the albums without files aren't monitored, so nothing is
	// searched for until the owner says.
	for _, title := range []string{"Lowland Static", "Copper Wire Hymns", "Live at Pier Hall"} {
		if albums[title]["monitored"] != false {
			t.Errorf("%s is monitored: %v", title, albums[title])
		}
	}
	if after := snapshot(t, w.media); after != before {
		t.Fatalf("adding wrote to the media folders:\nbefore %s\nafter  %s", before, after)
	}
	found = foundByName(t, w.c)
	if _, still := found["The Northern Arc"]; still {
		t.Errorf("still found on disk after adding: %+v", found)
	}

	// Match to…: the unknown folder, added as the artist picked.
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(odd.ID))+"/add",
		map[string]any{"mbid": testfakes.ArtistMBID(2), "monitor": "none"}, &added), http.StatusOK)
	if added["title"] != "Brightwater" || added["linked"] != float64(0) || added["unlinked"] != float64(2) {
		t.Errorf("matched to Brightwater: %v", added)
	}
	ar = w.artist(t, added["id"].(float64))
	if p, _ := ar["path"].(string); !strings.HasSuffix(p, "/Unheard Of Ensemble") {
		t.Errorf("Brightwater's folder: %v", ar["path"])
	}
}

// The title page's "● On Plex" (item 105): a title that isn't in the
// library is looked up on the connected servers by its TMDB id.
func TestPlayLinksForATitleNotInTheLibrary(t *testing.T) {
	hw := newHouseholdWorld(t)
	connectPlexViaAPI(t, hw)
	links := func(kind, tmdb, title, year string) []map[string]any {
		t.Helper()
		var pl struct {
			Links []map[string]any `json:"links"`
		}
		q := url.Values{"kind": {kind}, "tmdbId": {tmdb}, "title": {title}, "year": {year}}
		expect(t, hw.c.do("GET", "/api/v1/play/title?"+q.Encode(), nil, &pl), http.StatusOK)
		return pl.Links
	}
	// Glass Harbour is on both servers and not in the library.
	got := links("film", "812002", "Glass Harbour", "2025")
	kinds := map[string]string{}
	for _, l := range got {
		kinds[l["kind"].(string)] = l["url"].(string)
	}
	if len(got) != 2 || !strings.Contains(kinds["plex"], "5101") || !strings.Contains(kinds["jellyfin"], "jf-glass-harbour") {
		t.Fatalf("Glass Harbour: %v", got)
	}
	// A series, in the servers' TV libraries.
	got = links("series", "1001001", "Undertow", "2025")
	kinds = map[string]string{}
	for _, l := range got {
		kinds[l["kind"].(string)] = l["url"].(string)
	}
	if len(got) != 2 || !strings.Contains(kinds["plex"], "5201") || !strings.Contains(kinds["jellyfin"], "jf-undertow") {
		t.Errorf("Undertow: %v", got)
	}
	// On neither.
	if got = links("film", "812011", "Little Thunder", "2025"); len(got) != 0 {
		t.Errorf("Little Thunder: %v", got)
	}
	// Found once, it's kept for a day under its TMDB id (as Play's links
	// are): asked again, Plex isn't.
	searches := func() int {
		n := 0
		for _, r := range hw.plex.Requests() {
			if strings.HasPrefix(r, "pms GET /library/sections/") && strings.HasSuffix(r, "/all") {
				n++
			}
		}
		return n
	}
	n := searches()
	if got = links("film", "812002", "Glass Harbour", "2025"); len(got) != 2 || searches() != n {
		t.Errorf("Glass Harbour again: %v, %d more searches on Plex", got, searches()-n)
	}
	expect(t, hw.c.do("GET", "/api/v1/play/title?kind=film&tmdbId=812002&title=", nil, nil), http.StatusBadRequest)
}

// The title page's gates hold for its play links too (item 159 A-5): a
// kids account gets no links for a title above its limit that the library
// hasn't got, and an account without Discover can't ask about titles
// outside the library at all, as the title page itself refuses them.
func TestPlayLinksForATitleKeepTheTitlePagesGates(t *testing.T) {
	hw := newHouseholdWorld(t)
	connectPlexViaAPI(t, hw)
	// Glass Harbour (12A) is on both servers and not in the library.
	q := url.Values{"kind": {"film"}, "tmdbId": {"812002"}, "title": {"Glass Harbour"}, "year": {"2025"}}.Encode()
	var pl struct {
		Links []map[string]any `json:"links"`
	}
	expect(t, hw.c.do("GET", "/api/v1/play/title?"+q, nil, &pl), http.StatusOK)
	if len(pl.Links) != 2 {
		t.Fatalf("the owner's links: %v", pl.Links)
	}

	theo, _ := hw.member(t, "Theo", "kids", "theo") // limit PG, Discover on
	pl.Links = nil
	expect(t, theo.do("GET", "/api/v1/play/title?"+q, nil, &pl), http.StatusOK)
	if len(pl.Links) != 0 {
		t.Errorf("a kids account limited to PG got a 12A film's links: %v", pl.Links)
	}
	expect(t, theo.do("GET", "/api/v1/titles/film/812002", nil, nil), http.StatusNotFound)

	sam, samID := hw.member(t, "Sam", "member", "")
	expect(t, hw.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": []string{"overview", "films"}}, nil), http.StatusOK)
	expect(t, sam.do("GET", "/api/v1/titles/film/812002", nil, nil), http.StatusForbidden)
	expect(t, sam.do("GET", "/api/v1/play/title?"+q, nil, nil), http.StatusForbidden)

	// In the library, the Films page is enough, as for its title page.
	expect(t, hw.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "monitored": true, "search": false}, nil), http.StatusCreated)
	pl.Links = nil
	expect(t, sam.do("GET", "/api/v1/play/title?"+q, nil, &pl), http.StatusOK)
	if len(pl.Links) != 2 {
		t.Errorf("Sam's links for a library film: %v", pl.Links)
	}
}

// Item 155: an album folder put straight into the music folder ("1990 -
// Painkiller") was added as its artist's folder, so the artist's folder
// was the album's, where every album later monitored would download, and
// the album in it matched nothing. An album folder (its tracks in it, or in
// disc folders, or a "year - title" name) says so on Found on disk, and Add
// puts the artist in the music folder, named by the naming rules, and
// records the album's files where they are. Nothing on disk is written.
func TestFoundAlbumFolderInTheMusicFolder(t *testing.T) {
	w := newMusicWorld(t, nil)
	music := filepath.Join(w.media, "music")
	writeAlbum(t, filepath.Join(music, "2022 - Glass Weather"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "The Northern Arc",
		Album: "Glass Weather", Year: 2022, Tracks: testfakes.GlassWeatherTracks}))
	// No year in the name, the tracks in disc folders.
	writeAlbum(t, filepath.Join(music, "Tidewater"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "The Northern Arc",
		Album: "Tidewater", Year: 2020, Tracks: testfakes.NightswimmerTracks[:4], Folder: "CD1"}))
	// Tracks that don't say whose they are.
	writeAlbum(t, filepath.Join(music, "Field Recordings"), testfakes.AlbumFiles(testfakes.AlbumSpec{Album: "Field Recordings", Year: 2021,
		Tracks: testfakes.NightswimmerTracks[:2], Edit: func(_ int, _ *testfakes.MBTrack, tags []testfakes.AudioTag) []testfakes.AudioTag {
			out := tags[:0]
			for _, tg := range tags {
				if tg.Key != "ARTIST" && tg.Key != "ALBUMARTIST" {
					out = append(out, tg)
				}
			}
			return out
		}}))
	// An artist's folder stays one.
	writeAlbum(t, filepath.Join(music, "Brightwater", "Brightwater"), testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Brightwater",
		Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks[:3]}))

	runJob(t, w.c, "disk_scan")
	found := foundByName(t, w.c)
	gw := found["2022 - Glass Weather"]
	if gw.Title != "The Northern Arc" || !strings.HasPrefix(gw.Note, "This looks like an album: Glass Weather (2022), The Northern Arc.") {
		t.Errorf("the album folder's row: %+v", gw)
	}
	if tw := found["Tidewater"]; !strings.HasPrefix(tw.Note, "This looks like an album: Tidewater (2020), The Northern Arc.") {
		t.Errorf("the album in disc folders: %+v", tw)
	}
	if fr := found["Field Recordings"]; fr.Title != "" || !strings.Contains(fr.Note, "don't name the artist") {
		t.Errorf("the album without an artist: %+v", fr)
	}
	if bw := found["Brightwater"]; bw.Title != "Brightwater" || bw.Note != "" {
		t.Errorf("the artist's folder: %+v", bw)
	}
	before := snapshot(t, w.media)

	var added map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(gw.ID))+"/add", map[string]any{}, &added), http.StatusOK)
	if added["kind"] != "artist" || added["title"] != "The Northern Arc" || added["linked"] != float64(8) {
		t.Fatalf("add: %v", added)
	}
	if s, _ := added["summary"].(string); !strings.Contains(s, "Glass Weather matched (8 files") {
		t.Errorf("summary %q", s)
	}
	ar := w.waitArtistReady(t, added["id"].(float64), 30*time.Second)
	if p, _ := ar["path"].(string); filepath.Clean(filepath.FromSlash(p)) != filepath.Join(music, "The Northern Arc") {
		t.Errorf("the artist's folder is %v, want %s: the music folder's, not the album's", ar["path"], filepath.Join(music, "The Northern Arc"))
	}
	waitFor(t, "Glass Weather's files joined to its tracks", 20*time.Second, func() bool {
		return albumsByTitle(w.artist(t, added["id"].(float64)))["Glass Weather"]["trackFiles"] == float64(8)
	})
	albums := albumsByTitle(w.artist(t, added["id"].(float64)))
	if albums["Glass Weather"]["monitored"] != true || albums["Lowland Static"]["monitored"] != false {
		t.Errorf("existing: Glass Weather monitored, the rest not; got %v / %v", albums["Glass Weather"], albums["Lowland Static"])
	}

	// The second album folder joins the artist the library has now.
	var more map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(found["Tidewater"].ID))+"/add", map[string]any{}, &more), http.StatusOK)
	if more["id"] != added["id"] || more["linked"] != float64(4) {
		t.Errorf("Tidewater: %v, want its 4 files on The Northern Arc (%v)", more, added["id"])
	}
	if s, _ := more["summary"].(string); !strings.HasPrefix(s, "The Northern Arc is in the library already · Tidewater matched (4 files") {
		t.Errorf("summary %q", s)
	}

	var prob map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(found["Field Recordings"].ID))+"/add", map[string]any{}, &prob), http.StatusUnprocessableEntity)
	if prob["title"] != "Pick the artist" {
		t.Errorf("an album whose tracks don't name the artist: %v", prob)
	}
	if after := snapshot(t, w.media); after != before {
		t.Fatalf("adding wrote to the media folders:\nbefore %s\nafter  %s", before, after)
	}
	runJob(t, w.c, "disk_scan")
	found = foundByName(t, w.c)
	for _, name := range []string{"2022 - Glass Weather", "Tidewater"} {
		if _, still := found[name]; still {
			t.Errorf("%s is still found on disk once its files are recorded", name)
		}
	}
}
