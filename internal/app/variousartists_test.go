package app_test

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 161: MusicBrainz's Various Artists credits every compilation there
// is. Adding it as an artist paged through 2,000 near-random compilations
// and linked almost none of the owner's. The fake MusicBrainz answers a
// read of its whole catalogue as the real one would, and counts it
// (VABrowses); every test here ends with that count at 0. In temp folders.

func vaComp(album string, tr []testfakes.MBTrack) []testfakes.TorrentFile {
	return testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Various Artists", Album: album, Year: 2013, Tracks: tr})
}

// A music root's Various Artists folder: each compilation is looked up on
// its own by its title, track count and lengths, and only sure ones are
// added, under a Various Artists that holds just those; disc folders are
// one album; what matches nothing, or more than one, stays listed with
// why; nothing on disk is written.
func TestAVariousArtistsFolderAddsItsCompilationsOneAtATime(t *testing.T) {
	w := newMusicWorld(t, nil)
	va := filepath.Join(w.media, "music", "Various Artists")
	writeAlbum(t, filepath.Join(va, "Harbour Lights - Songs of the Coast"), vaComp("Harbour Lights: Songs of the Coast", testfakes.HarbourLightsTracks))
	writeAlbum(t, filepath.Join(va, "Tidal Hits Vol. 7 Disc 1"), vaComp("Tidal Hits Vol. 7", testfakes.TidalHitsTracks[:6]))
	writeAlbum(t, filepath.Join(va, "Tidal Hits Vol. 7 Disc 2"), vaComp("Tidal Hits Vol. 7", testfakes.TidalHitsTracks[6:]))
	// Two groups of this title: its 9 tracks are the first's (the other has 18).
	writeAlbum(t, filepath.Join(va, "Lantern Season (Original Soundtrack)"), vaComp("Lantern Season (Original Soundtrack)", testfakes.LanternSeasonTracks))
	// Two groups of this title with these very tracks: not sure, so listed.
	writeAlbum(t, filepath.Join(va, "Kitchen Radio 2014"), vaComp("Kitchen Radio 2014", testfakes.KitchenRadioTracks))
	// No such compilation.
	writeAlbum(t, filepath.Join(va, "Mystery Mixtape"), vaComp("Mystery Mixtape", testfakes.KitchenRadioTracks[:3]))
	writeAlbum(t, va, testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Various Artists", Album: "Stray", Year: 2013, Tracks: testfakes.KitchenRadioTracks[:1]}))

	runJob(t, w.c, "disk_scan")
	it, ok := foundByName(t, w.c)["Various Artists"]
	if !ok || it.Title != "Various Artists" || !it.CanAdd || !strings.HasPrefix(it.Note, "Compilations: each album is added on its own") {
		t.Fatalf("the Various Artists folder: %+v", it)
	}
	before := snapshot(t, w.media)

	var added map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(it.ID))+"/add", map[string]any{}, &added), http.StatusOK)
	if added["kind"] != "artist" || added["title"] != "Various Artists" ||
		!strings.Contains(jsonText(added), "Looking up 5 compilations on MusicBrainz, one at a time") {
		t.Fatalf("add: %v", added)
	}
	var row foundItem
	waitFor(t, "the compilations looked up", 60*time.Second, func() bool {
		row = foundByName(t, w.c)["Various Artists"]
		return strings.Contains(row.Note, "Not in the library yet")
	})
	for _, want := range []string{
		"Kitchen Radio 2014 (2 compilations called “Kitchen Radio 2014” on MusicBrainz have these 6 tracks, so which one isn't sure)",
		"Mystery Mixtape (MusicBrainz has no compilation called “Mystery Mixtape”)",
		"1 track sit in the folder itself",
	} {
		if !strings.Contains(row.Note, want) {
			t.Errorf("the row's note %q lacks %q", row.Note, want)
		}
	}
	if strings.Contains(row.Note, "Harbour Lights") || strings.Contains(row.Note, "Tidal Hits") || strings.Contains(row.Note, "Lantern Season") {
		t.Errorf("an added compilation is still listed: %q", row.Note)
	}

	id := added["id"].(float64)
	var albums map[string]map[string]any
	waitFor(t, "the compilations' files joined to their tracks", 30*time.Second, func() bool {
		albums = albumsByTitle(w.artist(t, id))
		return albums["Harbour Lights: Songs of the Coast"]["trackFiles"] == float64(10) &&
			albums["Tidal Hits Vol. 7"]["trackFiles"] == float64(11) && albums["Lantern Season (Original Soundtrack)"]["trackFiles"] == float64(9)
	})
	if len(albums) != 3 {
		t.Errorf("Various Artists holds %d albums, want the 3 added: %v", len(albums), albums)
	}
	for title, al := range albums {
		if al["monitored"] != true {
			t.Errorf("%s isn't monitored: %v", title, al)
		}
	}
	if after := snapshot(t, w.media); after != before {
		t.Fatalf("adding wrote to the media folders:\nbefore %s\nafter  %s", before, after)
	}

	// Looked at again: still listed, and still saying why.
	runJob(t, w.c, "disk_scan")
	if again := foundByName(t, w.c)["Various Artists"]; again.Note != row.Note {
		t.Errorf("after a scan the note is %q, was %q", again.Note, row.Note)
	}
	if n := w.mb.VABrowses(); n != 0 {
		t.Fatalf("Various Artists' whole catalogue was read %d times", n)
	}
	if n := w.mb.Violations(); n != 0 {
		t.Errorf("%d requests broke MusicBrainz's one a second", n)
	}
}

// The class: every way Various Artists could come into the library whole.
// Music's Add (by id, or from a search result), an album folder in the
// music folder whose tracks say Various Artists (item 155's), an artist's
// folder matched to Various Artists with Match to…, and the refresh of a
// Various Artists already in the library (one added whole before v0.4.4,
// or brought by the *arr importer). The dry-run music scan's way is
// musicscan's test.
func TestVariousArtistsIsNeverAddedWhole(t *testing.T) {
	w := newMusicWorld(t, nil)
	music := filepath.Join(w.media, "music")

	// Music's Add.
	for _, body := range []map[string]any{
		{"mbid": testfakes.VariousArtistsMBID},
		{"mbid": testfakes.VariousArtistsMBID, "name": "Various Artists", "type": "Other"},
	} {
		var prob map[string]any
		expect(t, w.c.do("POST", "/api/v1/music/artists", body, &prob), http.StatusUnprocessableEntity)
		if prob["title"] != "Various Artists isn't added whole" || !strings.Contains(jsonText(prob), "Found on disk") {
			t.Errorf("add %v: %v", body, prob)
		}
	}

	// An album folder whose tracks say Various Artists: that compilation.
	writeAlbum(t, filepath.Join(music, "Harbour Lights (2014)"), vaComp("Harbour Lights: Songs of the Coast", testfakes.HarbourLightsTracks))
	// An artist's folder the owner matches to Various Artists: its folders' compilations.
	writeAlbum(t, filepath.Join(music, "Compilation Shelf", "Lantern Season OST"), vaComp("Lantern Season (Original Soundtrack)", testfakes.LanternSeasonTracks))
	runJob(t, w.c, "disk_scan")
	found := foundByName(t, w.c)
	one := found["Harbour Lights (2014)"]
	if one.Title != "Various Artists" || !strings.HasPrefix(one.Note, "This looks like a compilation: Harbour Lights: Songs of the Coast (2013)") {
		t.Errorf("the album folder: %+v", one)
	}
	var added map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(one.ID))+"/add", map[string]any{}, &added), http.StatusOK)
	if added["title"] != "Various Artists" || !strings.Contains(jsonText(added), "Added Harbour Lights: Songs of the Coast to Various Artists (10 files") {
		t.Fatalf("the album folder's add: %v", added)
	}
	id := added["id"].(float64)
	shelf := found["Compilation Shelf"]
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(shelf.ID))+"/add",
		map[string]any{"mbid": testfakes.VariousArtistsMBID}, &added), http.StatusOK)
	if added["id"] != id {
		t.Fatalf("matched to Various Artists: %v (Various Artists is %v)", added, id)
	}
	waitFor(t, "both compilations' files joined", 60*time.Second, func() bool {
		albums := albumsByTitle(w.artist(t, id))
		return len(albums) == 2 && albums["Harbour Lights: Songs of the Coast"]["trackFiles"] == float64(10) &&
			albums["Lantern Season (Original Soundtrack)"]["trackFiles"] == float64(9)
	})

	// A Various Artists with an album it was never given (as one added
	// whole before v0.4.4 holds thousands): its refresh reads the
	// compilations it holds, not that one, and never the catalogue.
	if _, err := w.h.app.DB.SQL.Exec(`INSERT INTO albums (artist_id, mbid, title, clean_title, primary_type, secondary_types_json, monitored, added_at)
		VALUES (?, '00000000-0000-4000-8000-000000999999', 'Compilation 1', 'compilation1', 'album', '[]', 0, 0)`, int64(id)); err != nil {
		t.Fatal(err)
	}
	w.mb.Reset()
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/music/artists/"+jsonNum(id)+"/refresh", nil, &job), http.StatusAccepted)
	waitFor(t, "the refresh", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/jobs/"+jsonNum(job["id"].(float64)), nil, &job)
		return job["status"] == "done" || job["status"] == "failed"
	})
	if job["status"] != "done" {
		t.Fatalf("the refresh: %v", job)
	}
	for _, r := range w.mb.Requests() {
		if strings.Contains(r.Query, "000000999999") {
			t.Errorf("the refresh read an album Various Artists wasn't given: %s?%s", r.Path, r.Query)
		}
	}
	if n := w.mb.VABrowses(); n != 0 {
		t.Fatalf("Various Artists' whole catalogue was read %d times", n)
	}
	if n := len(albumsByTitle(w.artist(t, id))); n != 3 {
		t.Errorf("Various Artists holds %d albums after its refresh, want 3", n)
	}
}
