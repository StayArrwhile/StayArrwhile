package app_test

import (
	"context"
	"crypto/sha256"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// musicWorld is the series world (fixture clock, schedules off) plus fake
// MusicBrainz and Cover Art Archive. Albums download through the fake
// torznab indexer and qBittorrent, which writes synthetic FLAC files.
type musicWorld struct {
	*seriesWorld
	mb  *testfakes.MusicBrainz
	caa *testfakes.CoverArt
}

func newMusicWorld(t *testing.T, releases []testfakes.Release) *musicWorld {
	t.Helper()
	return newMusicWorldWith(t, releases, nil)
}

// newMusicWorldWith is newMusicWorld with more options.
func newMusicWorldWith(t *testing.T, releases []testfakes.Release, more func(*app.Options)) *musicWorld {
	t.Helper()
	mb := testfakes.NewMusicBrainz()
	t.Cleanup(mb.Close)
	caa := testfakes.NewCoverArt()
	t.Cleanup(caa.Close)
	sw := newSeriesWorldWith(t, releases, func(o *app.Options) {
		o.MusicBrainzURL = mb.URL
		o.CoverArtURL = caa.URL
		if more != nil {
			more(o)
		}
	})
	sw.qbit.Content = sw.torznab.ContentFor
	return &musicWorld{seriesWorld: sw, mb: mb, caa: caa}
}

func (w *musicWorld) addArtist(t *testing.T, mbid string, body map[string]any) map[string]any {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	body["mbid"] = mbid
	var ar map[string]any
	expect(t, w.c.do("POST", "/api/v1/music/artists", body, &ar), http.StatusCreated)
	return ar
}

func (w *musicWorld) artist(t *testing.T, id float64) map[string]any {
	t.Helper()
	var ar map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/artists/"+jsonNum(id), nil, &ar), http.StatusOK)
	return ar
}

func albumsByTitle(ar map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, a := range ar["albums"].([]any) {
		m := a.(map[string]any)
		out[m["title"].(string)] = m
	}
	return out
}

// waitArtistReady waits until every album has its track list and cover.
func (w *musicWorld) waitArtistReady(t *testing.T, id float64, timeout time.Duration) map[string]any {
	t.Helper()
	var ar map[string]any
	waitFor(t, "track lists and covers", timeout, func() bool {
		ar = w.artist(t, id)
		if ar["refreshing"] == true {
			return false
		}
		for _, a := range ar["albums"].([]any) {
			if a.(map[string]any)["cover"] != true {
				return false
			}
		}
		return true
	})
	return ar
}

// TestNorthernArcAdded is checklist item 1: adding The Northern Arc fetches
// its 6 albums with covers in under 10 s, and the fake MusicBrainz (which
// answers 503 to any request less than a second after the previous one)
// sees the limit kept.
func TestNorthernArcAdded(t *testing.T) {
	w := newMusicWorld(t, nil)
	var hits []map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/lookup?term=The+Northern+Arc", nil, &hits), http.StatusOK)
	if len(hits) == 0 || hits[0]["name"] != "The Northern Arc" {
		t.Fatalf("lookup: %v", hits)
	}
	start := time.Now()
	ar := w.addArtist(t, hits[0]["mbid"].(string), nil)
	if ar["metadataProfile"] != "Albums + EPs" || ar["profileName"] != "Lossless" {
		t.Errorf("defaults: metadata %v, profile %v", ar["metadataProfile"], ar["profileName"])
	}
	ar = w.waitArtistReady(t, ar["id"].(float64), 10*time.Second)
	took := time.Since(start)
	// A timing budget, enforced without the race detector only (race_on_test.go):
	// under -race, beside six other shards, it measured 12.5 s on CI (v0.4.3).
	if took >= 10*time.Second && !raceEnabled {
		t.Errorf("6 albums with covers took %s", took)
	}
	albums := albumsByTitle(ar)
	var titles []string
	for k := range albums {
		titles = append(titles, k)
	}
	sort.Strings(titles)
	want := []string{"Copper Wire Hymns", "Glass Weather", "Live at Pier Hall", "Lowland Static", "Nightswimmer", "Tidewater"}
	if strings.Join(titles, "|") != strings.Join(want, "|") {
		t.Fatalf("albums %v, want %v (singles and the compilation are left out by Albums + EPs)", titles, want)
	}
	if n := albums["Glass Weather"]["tracks"].(float64); n != 8 {
		t.Errorf("Glass Weather has %v tracks on its chosen release (want the 8-track standard edition)", n)
	}
	if albums["Live at Pier Hall"]["tracks"].(float64) != 8 {
		t.Errorf("the 2×CD live album: %v", albums["Live at Pier Hall"])
	}
	n := albums["Nightswimmer"]
	if n["releaseDate"] != "2026-11-25" || n["state"] != "unreleased" || n["tag"] != "○ WED 25 NOV" || n["monitored"] != true {
		t.Errorf("Nightswimmer: %v", n)
	}
	if !strings.Contains(ar["summary"].(string), "“Nightswimmer” is out Wednesday 25 November and will be grabbed automatically.") {
		t.Errorf("summary %q", ar["summary"])
	}
	// The covers are served from the local cache.
	resp := w.c.do("GET", "/api/v1/music/albums/"+jsonNum(albums["Tidewater"]["id"].(float64))+"/cover", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "image/png") {
		t.Errorf("cover: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	reqs := w.mb.Requests()
	if v := w.mb.Violations(); v != 0 {
		t.Errorf("%d of %d MusicBrainz requests broke the 1 per second limit", v, len(reqs))
	}
	for i, r := range reqs {
		if r.Status != http.StatusOK {
			t.Errorf("request %d (%s) answered %d", i, r.Path, r.Status)
		}
		if !strings.HasPrefix(r.UserAgent, "StayArrwhile/test ( https://github.com/StayArrwhile/StayArrwhile )") {
			t.Errorf("User-Agent %q", r.UserAgent)
		}
		if i > 0 {
			if gap := r.At.Sub(reqs[i-1].At); gap < time.Second-5*time.Millisecond {
				t.Errorf("requests %d and %d %s apart", i-1, i, gap)
			}
		}
	}
	t.Logf("6 albums with covers in %s; %d MusicBrainz requests (min gap ≥ 1 s), %d covers", took.Round(time.Millisecond), len(reqs), w.caa.Count())

	var st map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/status", nil, &st), http.StatusOK)
	if st["intervalMs"].(float64) != 1000 || st["requests"].(float64) != float64(len(reqs)) {
		t.Errorf("status %v", st)
	}
}

func sha(t *testing.T, p string) [32]byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(b)
}

// TestBrightwaterImported is checklist item 2: the Brightwater album
// downloads, matches 11/11 tracks and imports as
// Brightwater/Brightwater (2026)/01 - Brightwater.flac … with every file
// byte-for-byte the one downloaded (tags untouched).
func TestBrightwaterImported(t *testing.T) {
	w := newMusicWorld(t, testfakes.AlbumReleases())
	ar := w.addArtist(t, testfakes.ArtistMBID(2), map[string]any{"search": true})
	id := ar["id"].(float64)
	var bright map[string]any
	waitFor(t, "Brightwater imported", 20*time.Second, func() bool {
		bright = albumsByTitle(w.artist(t, id))["Brightwater"]
		return bright != nil && bright["state"] == "ondisk"
	})
	if bright["tag"] != "● FLAC 24/96" || bright["trackFiles"].(float64) != 11 || bright["tracks"].(float64) != 11 {
		t.Errorf("album card: %v", bright)
	}
	var al map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/albums/"+jsonNum(bright["id"].(float64)), nil, &al), http.StatusOK)
	rows := al["trackRows"].([]any)
	src := filepath.Join(w.downloads, "Brightwater-Brightwater-24BIT-96KHZ-WEB-FLAC-2026-GRP")
	for i, r := range rows {
		row := r.(map[string]any)
		title := testfakes.BrightwaterTracks[i].Title
		name := filepath.ToSlash(filepath.Join(w.media, "music", "Brightwater", "Brightwater (2026)")) + "/" + twoDigits(i+1) + " - " + title + ".flac"
		if row["path"] != name || row["state"] != "ondisk" || row["format"] != "FLAC 24/96" || row["status"] != "● On disk" {
			t.Errorf("track %d: %v (want %s)", i+1, row, name)
			continue
		}
		if sha(t, filepath.FromSlash(name)) != sha(t, filepath.Join(src, twoDigits(i+1)+" - "+title+".flac")) {
			t.Errorf("%s isn't byte-for-byte the downloaded file", name)
		}
	}
	if len(rows) != 11 {
		t.Fatalf("%d track rows", len(rows))
	}
	var hist []map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/artists/"+jsonNum(id)+"/history", nil, &hist), http.StatusOK)
	imported := false
	for _, h := range hist {
		if h["event"] == "imported" {
			d := h["data"].(map[string]any)
			imported = d["tracks"].(float64) == 11 && d["of"].(float64) == 11 && d["confidence"].(float64) >= 80 && h["itemTitle"] == "Brightwater · Brightwater"
			if !imported {
				t.Errorf("history: %v", h)
			}
		}
	}
	if !imported {
		t.Errorf("no import in history: %v", hist)
	}
	// The MP3 of the same album lost: the profile is Lossless.
	for _, n := range w.qbit.Added() {
		if strings.Contains(n, "WEB-2026-GRP") && !strings.Contains(n, "FLAC") {
			t.Errorf("grabbed the MP3 release %s", n)
		}
	}
	if v := w.mb.Violations(); v != 0 {
		t.Errorf("%d MusicBrainz requests broke the limit", v)
	}
}

func twoDigits(n int) string {
	if n < 10 {
		return "0" + jsonNum(float64(n))
	}
	return jsonNum(float64(n))
}

// TestLowConfidenceNeedsYou is checklist item 3: a "Glass Weather" whose
// files are another album's waits in Needs you with the tracks side by
// side; "Import the matches anyway" then imports.
func TestLowConfidenceNeedsYou(t *testing.T) {
	w := newMusicWorld(t, testfakes.AlbumReleases())
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "none"})
	ar = w.waitArtistReady(t, ar["id"].(float64), 10*time.Second)
	glass := albumsByTitle(ar)["Glass Weather"]
	gid := jsonNum(glass["id"].(float64))
	var res map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/albums/"+gid+"/releases", nil, &res), http.StatusOK)
	var guid string
	reasons := map[string]string{}
	for _, d := range res["decisions"].([]any) {
		m := d.(map[string]any)
		c := m["candidate"].(map[string]any)
		title := c["title"].(string)
		for _, rj := range m["rejections"].([]any) {
			if r := rj.(map[string]any); r["code"] == "discography_pack" {
				reasons[title] = r["message"].(string)
			}
		}
		if title == "The Northern Arc - Glass Weather (2022) [FLAC]" {
			guid = c["guid"].(string)
		}
	}
	disco := "The Northern Arc - Discography 2016-2024 (Lowland Static, Copper Wire Hymns, Tidewater, Glass Weather, Live at Pier Hall) [FLAC]"
	if reasons[disco] != "A discography pack, not this album; discography packs are turned off" {
		t.Errorf("discography pack: %q", reasons[disco])
	}
	if guid == "" {
		t.Fatalf("no Glass Weather release in %v", res)
	}
	expect(t, w.c.do("POST", "/api/v1/music/albums/"+gid+"/releases/grab", map[string]any{"guid": guid}, nil), http.StatusCreated)
	var blocked map[string]any
	waitFor(t, "the import to wait in Needs you", 20*time.Second, func() bool {
		var q map[string]any
		w.c.do("GET", "/api/v1/queue", nil, &q)
		for _, it := range q["items"].([]any) {
			m := it.(map[string]any)
			if m["status"] == "blocked" && m["itemKind"] == "album" {
				blocked = m
				return true
			}
		}
		return false
	})
	b := blocked["blocked"].(map[string]any)
	if b["code"] != "low_confidence" || b["title"] != "Import needs you: the tracks don't clearly match" {
		t.Fatalf("blocked: %v", b)
	}
	match := b["match"].(map[string]any)
	rows := match["rows"].([]any)
	if len(rows) != 8 || match["confidence"].(float64) >= 80 || match["threshold"].(float64) != 80 {
		t.Fatalf("match: %v", match)
	}
	first := rows[0].(map[string]any)
	if first["title"] != "Barometer Falling" || first["fileTitle"] != "Tideline" || first["durationMs"].(float64) != 262000 ||
		first["fileDurationMs"].(float64) != 235000 || first["file"] != "01 - Tideline.flac" || !strings.Contains(first["why"].(string), "title differs") {
		t.Errorf("row 1: %v", first)
	}
	if blocked["itemTitle"] != "The Northern Arc" || blocked["label"] != "album · Glass Weather (2022)" {
		t.Errorf("queue line: %v / %v", blocked["itemTitle"], blocked["label"])
	}
	// Nothing was placed while it waited.
	if entries, _ := os.ReadDir(filepath.Join(w.media, "music", "The Northern Arc")); len(entries) != 0 {
		t.Errorf("files placed before a decision: %v", entries)
	}
	expect(t, w.c.do("POST", "/api/v1/queue/"+jsonNum(blocked["id"].(float64))+"/resolve", map[string]any{"action": "import_anyway"}, nil), http.StatusAccepted)
	waitFor(t, "the forced import", 20*time.Second, func() bool {
		g := albumsByTitle(w.artist(t, ar["id"].(float64)))["Glass Weather"]
		return g["trackFiles"].(float64) > 0
	})
}

// TestNightswimmerReleaseDay is checklist item 4: Nightswimmer is in the
// Forecast's music lane on Wed 25 Nov, isn't grabbed before, and is
// searched for (and grabbed) as soon as its day begins.
func TestNightswimmerReleaseDay(t *testing.T) {
	w := newMusicWorld(t, testfakes.AlbumReleases()[4:])
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "future"})
	ar = w.waitArtistReady(t, ar["id"].(float64), 10*time.Second)
	night := albumsByTitle(ar)["Nightswimmer"]
	if night["monitored"] != true || albumsByTitle(ar)["Glass Weather"]["monitored"] != false {
		t.Fatalf("monitor future: %v", ar["albums"])
	}
	var fc map[string]any
	expect(t, w.c.do("GET", "/api/v1/forecast?from=2026-11-20", nil, &fc), http.StatusOK)
	found := false
	for _, d := range fc["days"].([]any) {
		day := d.(map[string]any)
		for _, it := range day["music"].([]any) {
			m := it.(map[string]any)
			if m["title"] == "Nightswimmer" {
				found = day["date"] == "2026-11-25" && m["subtitle"] == "The Northern Arc" && m["state"] == "waiting" && m["tag"] == "○ followed" &&
					m["kind"] == "album" && strings.HasPrefix(m["href"].(string), "/music/")
				if !found {
					t.Errorf("forecast item on %v: %v", day["date"], m)
				}
			}
		}
	}
	if !found {
		t.Fatalf("Nightswimmer isn't in the music lane: %v", fc["days"])
	}
	// Before the day: RSS sees the (early) release but holds it.
	w.runJob(t, "rss_sync")
	if len(w.qbit.Added()) != 0 {
		t.Fatalf("grabbed before release day: %v", w.qbit.Added())
	}
	// Tue 24 Nov 23:00 London: still nothing; then Wed 25 Nov 00:05.
	w.clock.Set(time.Date(2026, 11, 24, 23, 0, 0, 0, london(t)))
	w.runJob(t, "rss_sync")
	if len(w.qbit.Added()) != 0 {
		t.Fatalf("grabbed the evening before: %v", w.qbit.Added())
	}
	w.clock.Set(time.Date(2026, 11, 25, 0, 5, 0, 0, london(t)))
	job := w.runJob(t, "rss_sync")
	if !strings.Contains(job["message"].(string), "1 albums out today searched (Nightswimmer)") {
		t.Errorf("rss_sync: %v", job["message"])
	}
	if added := w.qbit.Added(); len(added) != 1 || added[0] != "The_Northern_Arc-Nightswimmer-WEB-FLAC-2026-GRP" {
		t.Fatalf("grabbed %v", added)
	}
	// Only once: the next run doesn't search again.
	job = w.runJob(t, "rss_sync")
	if strings.Contains(job["message"].(string), "out today") {
		t.Errorf("searched twice: %v", job["message"])
	}
}

// TestCoverMissingAndBackOff: an album without a front cover is marked so,
// and a 503 from MusicBrainz is waited out without breaking the limit.
func TestMusicBrainzBusy(t *testing.T) {
	w := newMusicWorld(t, nil)
	w.mb.FailNext(1)
	ar := w.addArtist(t, testfakes.ArtistMBID(3), nil)
	ar = w.waitArtistReady(t, ar["id"].(float64), 15*time.Second)
	if ar["albumCount"].(float64) != 1 {
		t.Errorf("Moth & Lantern: %v", ar)
	}
	rs := w.mb.Requests()
	if len(rs) < 2 || rs[0].Status != 503 {
		t.Errorf("first request should have met the 503: %v", rs)
	}
	if v := w.mb.Violations(); v != 0 {
		t.Errorf("%d requests broke the limit after the back-off", v)
	}
	resp := w.c.do("GET", "/api/v1/music/albums/999/cover", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown album cover: %d", resp.StatusCode)
	}
}

// TestTrackListArrivesAfterGrab: an album grabbed before MusicBrainz's
// track list is in (a Lidarr import's wanted albums) waits in Needs you,
// then imports by itself when the artist's refresh brings the track list.
func TestTrackListArrivesAfterGrab(t *testing.T) {
	w := newMusicWorld(t, testfakes.AlbumReleases())
	ar := w.addArtist(t, testfakes.ArtistMBID(3), map[string]any{"search": false})
	id := ar["id"].(float64)
	ar = w.waitArtistReady(t, id, 15*time.Second)
	moth := albumsByTitle(ar)["Moth & Lantern"]
	albumID := int64(moth["id"].(float64))
	// As if the track list had never been fetched.
	if _, err := w.h.app.DB.SQL.Exec("DELETE FROM album_releases WHERE album_id = ?", albumID); err != nil {
		t.Fatal(err)
	}
	var rel struct {
		Decisions []struct {
			Candidate struct {
				Title     string `json:"title"`
				GUID      string `json:"guid"`
				IndexerID int64  `json:"indexerId"`
			} `json:"candidate"`
		} `json:"decisions"`
	}
	expect(t, w.c.do("GET", "/api/v1/music/albums/"+jsonNum(float64(albumID))+"/releases", nil, &rel), http.StatusOK)
	grabbed := false
	for _, d := range rel.Decisions {
		if d.Candidate.Title == "Moth & Lantern - Moth & Lantern (2026) [FLAC 16-44]" {
			expect(t, w.c.do("POST", "/api/v1/music/albums/"+jsonNum(float64(albumID))+"/releases/grab",
				map[string]any{"guid": d.Candidate.GUID, "indexerId": d.Candidate.IndexerID}, nil), http.StatusCreated)
			grabbed = true
		}
	}
	if !grabbed {
		t.Fatalf("no Moth & Lantern release among %+v", rel.Decisions)
	}
	waitFor(t, "the import to wait for a track list", 20*time.Second, func() bool {
		var q struct {
			Items []struct {
				Status  string `json:"status"`
				Blocked *struct {
					Code string `json:"code"`
				} `json:"blocked"`
			} `json:"items"`
		}
		expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
		for _, it := range q.Items {
			if it.Status == "blocked" && it.Blocked != nil && it.Blocked.Code == "no_tracks" {
				return true
			}
		}
		return false
	})
	expect(t, w.c.do("POST", "/api/v1/music/artists/"+jsonNum(id)+"/refresh", nil, nil), http.StatusAccepted)
	waitFor(t, "the album imported after the refresh", 20*time.Second, func() bool {
		a := albumsByTitle(w.artist(t, id))["Moth & Lantern"]
		return a["state"] == "ondisk" && a["trackFiles"] == a["tracks"]
	})
	if v := w.mb.Violations(); v != 0 {
		t.Errorf("%d MusicBrainz requests broke the limit", v)
	}
}

// TestAddArtistAnswersAtOnce is field notes item 6: "Add and search" used
// to wait for the artist and every page of release groups from MusicBrainz
// (one request a second) before answering, with nothing on screen. Given
// the search result's name, the artist is added at once with no MusicBrainz
// call, the albums follow from the refresh job, and the artist page says
// how far it has got.
func TestAddArtistAnswersAtOnce(t *testing.T) {
	w := newMusicWorld(t, nil)
	var hits []map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/lookup?term=The+Northern+Arc", nil, &hits), http.StatusOK)
	h := hits[0]
	before := len(w.mb.Requests())
	start := time.Now()
	ar := w.addArtist(t, h["mbid"].(string), map[string]any{
		"name": h["name"], "sortName": h["sortName"], "type": h["type"], "country": h["country"],
		"disambiguation": h["disambiguation"], "monitor": "future",
	})
	took := time.Since(start)
	if n := len(w.mb.Requests()) - before; n != 0 {
		t.Errorf("adding called MusicBrainz %d times before answering", n)
	}
	if took > 900*time.Millisecond {
		t.Errorf("adding took %s; it should answer before the first MusicBrainz request", took)
	}
	if ar["name"] != "The Northern Arc" || len(ar["albums"].([]any)) != 0 {
		t.Fatalf("added: %v", ar)
	}
	// The artist page says what is happening while the job runs.
	sawFetching := false
	id := ar["id"].(float64)
	waitFor(t, "the albums to arrive", 15*time.Second, func() bool {
		a := w.artist(t, id)
		if f, ok := a["fetching"].(map[string]any); ok && f["message"] != "" {
			sawFetching = true
		}
		return len(a["albums"].([]any)) == 6 && a["fetching"] == nil
	})
	if !sawFetching {
		t.Error("the artist page never said what it was fetching")
	}
	ar = w.waitArtistReady(t, id, 10*time.Second)
	albums := albumsByTitle(ar)
	// "Monitor future" applied to the albums the job created: only the
	// unreleased one is monitored.
	for title, a := range albums {
		want := title == "Nightswimmer"
		if a["monitored"] != want {
			t.Errorf("%s monitored = %v, want %v (monitor future)", title, a["monitored"], want)
		}
	}
	if v := w.mb.Violations(); v != 0 {
		t.Errorf("%d MusicBrainz requests broke the 1 per second limit", v)
	}
}

// TestMissingAlbumsGrid is field-notes item 18: "Missing albums" lists the
// albums themselves (not the artists that have some), each with the
// edition it wants, and each can be searched on its own. The artist badge
// says "1 of 6 on disk" instead of the ambiguous "1 OF 6 ALBUMS".
func TestMissingAlbumsGrid(t *testing.T) {
	w := newMusicWorld(t, nil)
	var hits []map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/lookup?term=The+Northern+Arc", nil, &hits), http.StatusOK)
	ar := w.addArtist(t, hits[0]["mbid"].(string), nil)
	ar = w.waitArtistReady(t, ar["id"].(float64), 20*time.Second)
	albums := albumsByTitle(ar)

	// Glass Weather on disk: every track of its chosen edition has a file.
	ctx := context.Background()
	gw := int64(albums["Glass Weather"]["id"].(float64))
	trackIDs := int64s(t, w.h.app.DB, `SELECT t.id FROM tracks t JOIN albums al ON al.id = t.album_id
		WHERE al.id = ? AND t.release_id = al.selected_release_id`, gw)
	for i, id := range trackIDs {
		res, err := w.h.app.DB.SQL.ExecContext(ctx, `INSERT INTO media_files (kind, item_id, path, size, quality_id, date_added)
			VALUES ('track', ?, ?, 30000000, 1005, 0)`, gw, filepath.Join(w.media, "music", "gw", jsonNum(float64(i))+".flac"))
		if err != nil {
			t.Fatal(err)
		}
		fid, _ := res.LastInsertId()
		_, _ = w.h.app.DB.SQL.ExecContext(ctx, `UPDATE tracks SET file_id = ? WHERE id = ?`, fid, id)
	}

	var wanted []map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/albums/wanted", nil, &wanted), http.StatusOK)
	var titles []string
	for _, a := range wanted {
		titles = append(titles, a["title"].(string))
		if a["artistName"] != "The Northern Arc" || a["state"] != "missing" || !strings.Contains(a["edition"].(string), "tracks") {
			t.Errorf("wanted album %v", a)
		}
	}
	sort.Strings(titles)
	if got := strings.Join(titles, "|"); got != "Copper Wire Hymns|Live at Pier Hall|Lowland Static|Tidewater" {
		t.Errorf("missing albums %s (Glass Weather is on disk, Nightswimmer isn't out yet)", got)
	}

	// Music as rows (v0.3.0) finds the same albums by a shorter road: the
	// same count, and the same cards in the same order.
	var asRows map[string]any
	expect(t, w.c.do("GET", "/api/v1/library/rows?kind=music", nil, &asRows), http.StatusOK)
	if c := asRows["counts"].(map[string]any); c["wanted"] != float64(len(wanted)) || c["atSea"] != float64(0) {
		t.Errorf("rows counts = %v, want %d wanted", c, len(wanted))
	}
	var sea []string
	for _, r := range asRows["rows"].([]any) {
		if row := r.(map[string]any); row["id"] == "sea" {
			for _, it := range row["items"].([]any) {
				sea = append(sea, it.(map[string]any)["title"].(string))
			}
		}
	}
	var inOrder []string
	for _, a := range wanted {
		inOrder = append(inOrder, a["title"].(string))
	}
	if strings.Join(sea, "|") != strings.Join(inOrder, "|") {
		t.Errorf("rows' wanted albums = %v, want %v", sea, inOrder)
	}

	var list []map[string]any
	expect(t, w.c.do("GET", "/api/v1/music/artists", nil, &list), http.StatusOK)
	if list[0]["tag"] != "◐ PARTLY HERE" || !strings.HasPrefix(list[0]["status"].(string), "1 of 6 albums on disk") {
		t.Errorf("artist badge %q, status %q", list[0]["tag"], list[0]["status"])
	}

	// One album, as its Search button does.
	var job map[string]any
	tw := int64(albums["Tidewater"]["id"].(float64))
	expect(t, w.c.do("POST", "/api/v1/search/wanted", map[string]any{"kind": "album", "ids": []int64{tw}}, &job), http.StatusAccepted)
	job = waitJob(t, w.c, job)
	if msg, _ := job["message"].(string); !strings.HasPrefix(msg, "Searched 1 wanted albums") {
		t.Errorf("job %q", msg)
	}
	expect(t, w.c.do("GET", "/api/v1/music/albums/wanted", nil, &wanted), http.StatusOK)
	for _, a := range wanted {
		if a["title"] == "Tidewater" && a["lastSearchAt"].(float64) <= 0 {
			t.Errorf("Tidewater not marked searched: %v", a)
		}
	}
}

// TestArtistRefreshingWhileMusicBrainzRetries is field notes item 22: while
// the artist's refresh waits to try again after MusicBrainz said it was
// busy, the artist page said "not refreshing" with no albums, so it looked
// finished and empty. A refresh waiting to retry now counts as refreshing,
// and the page says when MusicBrainz is tried again instead of "0 of 0
// released tracks". The albums arrive when the retry runs.
func TestArtistRefreshingWhileMusicBrainzRetries(t *testing.T) {
	w := newMusicWorld(t, nil)
	ar := w.addArtist(t, testfakes.ArtistMBID(3), map[string]any{"search": false})
	id := ar["id"].(float64)
	w.waitArtistReady(t, id, 15*time.Second)
	// As between two attempts of a new artist's refresh: no albums yet, and
	// the job waits 60 s for its next attempt (the fixture clock stands
	// still, so it waits until the test moves it).
	db := w.h.app.DB.SQL
	if _, err := db.Exec("DELETE FROM albums WHERE artist_id = ?", int64(id)); err != nil {
		t.Fatal(err)
	}
	now := w.clock.Now()
	if _, err := db.Exec(`INSERT INTO jobs (kind, args_json, status, run_after, attempts, message, trigger, created_at)
		VALUES ('refresh_artist', ?, 'queued', ?, 1, ?, 'manual', ?)`,
		`{"artistId":`+jsonNum(id)+`,"search":false}`, now.Add(60*time.Second).UnixMilli(),
		"Failed (attempt 1 of 5): read the artist: MusicBrainz is busy (503 Service Unavailable). Trying again at 12:01.",
		now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	got := w.artist(t, id)
	if got["refreshing"] != true {
		t.Errorf("refreshing = %v while the refresh waits to retry", got["refreshing"])
	}
	wait, _ := got["waiting"].(map[string]any)
	if wait == nil || wait["retryInS"] != float64(60) || wait["busy"] != true {
		t.Fatalf("waiting = %v", got["waiting"])
	}
	if note := got["coverageNote"].(string); note != "MusicBrainz is busy, trying again in 60 s." {
		t.Errorf("coverage note %q", note)
	}
	// The retry comes due and brings the albums.
	w.clock.Advance(61 * time.Second)
	ar = w.waitArtistReady(t, id, 20*time.Second)
	if ar["albumCount"].(float64) != 1 || ar["waiting"] != nil {
		t.Errorf("after the retry: albums %v, waiting %v", ar["albumCount"], ar["waiting"])
	}
}
