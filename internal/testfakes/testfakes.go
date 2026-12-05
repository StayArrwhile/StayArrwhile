// Package testfakes provides httptest fakes of TMDB, Newznab/Torznab
// indexers, qBittorrent and SABnzbd. Tests and the e2e harness use them so
// nothing ever touches real services or the owner's media.
package testfakes

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // BitTorrent v1 info hashes are SHA-1
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// --- TMDB ---

// Film is a fake TMDB film.
type Film struct {
	ID       int
	IMDb     string
	Title    string
	Year     int
	Runtime  int
	Language string
	Overview string
	Digital  string // YYYY-MM-DD
	Status   string
	// Cert is the GB certification ("" = 12A).
	Cert string
	// Tagline, when TMDB has one (v0.3.2).
	Tagline string
	// Quiet films are found by id and by search, but are in no list
	// (trending, popular, recommendations), so adding one changes no row.
	Quiet bool
	// Spoken are the ISO codes of its spoken languages (item 174); nil
	// serves the original language alone, as TMDB lists most films.
	Spoken []string
}

// Collection is a fake TMDB film collection (v0.3.2).
type Collection struct {
	ID       int
	Name     string
	Overview string
	Parts    []int // film ids, in release order
}

// Collections are the fixture collections (all invented). TMDB's own
// names end in "Collection".
var Collections = []Collection{
	{ID: 5001, Name: "The Northern Coast Collection", Overview: "Three films from the same stretch of coast.", Parts: []int{812001, 812002, 812008}},
	{ID: 5002, Name: "Tidewater Tales Collection", Overview: "Two stories of birds, boats and the people who keep them.", Parts: []int{812003, 812012}},
	// Three quiet films nothing else in the fixtures uses, so a browser test
	// can add two of them and see "2 of 3 here".
	{ID: 5003, Name: "Lanternfall Collection", Overview: "One long night on the breakwater, in three parts.", Parts: []int{812021, 812022, 812023}},
}

// collectionOf is the collection a film belongs to, if any.
func collectionOf(filmID int) (Collection, bool) {
	for _, c := range Collections {
		for _, p := range c.Parts {
			if p == filmID {
				return c, true
			}
		}
	}
	return Collection{}, false
}

func (c Collection) summaryJSON() map[string]any {
	return map[string]any{"id": c.ID, "name": c.Name, "poster_path": fmt.Sprintf("/cp%d.jpg", c.ID), "backdrop_path": fmt.Sprintf("/cb%d.jpg", c.ID)}
}

// Films are the fixture films (all invented).
var Films = []Film{
	{ID: 812001, IMDb: "tt9120010", Title: "Northlight", Year: 2024, Runtime: 112, Language: "en", Overview: "A lighthouse keeper's last winter on the northern coast.", Digital: "2024-06-04", Status: "Released", Tagline: "The last light on the northern coast."},
	{ID: 812002, IMDb: "tt9120020", Title: "Glass Harbour", Year: 2025, Runtime: 104, Language: "en", Overview: "A harbour town holds its breath for one storm.", Digital: "2025-03-11", Status: "Released"},
	{ID: 812003, IMDb: "tt9120030", Title: "Kestrel", Year: 2024, Runtime: 128, Language: "en", Overview: "A falconer and a stolen bird.", Digital: "2024-09-17", Status: "Released"},
	{ID: 812004, IMDb: "tt9120040", Title: "Halcyon Road", Year: 2026, Runtime: 117, Language: "en", Overview: "Two sisters drive the coast road one last time.", Digital: "2026-11-24", Status: "Released"},
	{ID: 812005, IMDb: "tt9120050", Title: "The Quiet Year", Year: 2023, Runtime: 96, Language: "en", Overview: "A village agrees to say nothing for a year.", Digital: "2023-05-02", Status: "Released"},
	{ID: 812006, IMDb: "tt9120060", Title: "Copper Moon", Year: 2026, Runtime: 141, Language: "en", Overview: "Miners on the far side.", Digital: "2026-10-06", Status: "Released"},
	{ID: 812007, IMDb: "tt9120070", Title: "Wren", Year: 2025, Runtime: 88, Language: "fr", Overview: "A small bird, a long migration.", Digital: "2025-08-19", Status: "Released"},
	{ID: 812008, IMDb: "tt9120080", Title: "Fathom", Year: 2026, Runtime: 109, Language: "en", Overview: "Divers find something that should not be there.", Digital: "2026-11-26", Status: "In Production"},
	// Phase 6 requests (design/fixtures.md): Saltmarsh (Sam, pending), Little
	// Thunder (Theo, kids), Ferryman (Sam), Kite Season (Mia, Blu-ray Mon 23).
	{ID: 812010, IMDb: "tt9120100", Title: "Saltmarsh", Year: 2026, Runtime: 101, Language: "en", Overview: "Two birdwatchers and a disappearing island.", Digital: "2026-10-20", Status: "Released", Cert: "15"},
	{ID: 812011, IMDb: "tt9120110", Title: "Little Thunder", Year: 2025, Runtime: 84, Language: "en", Overview: "A storm cloud too small to rain.", Digital: "2025-07-01", Status: "Released", Cert: "U"},
	{ID: 812012, IMDb: "tt9120120", Title: "Ferryman", Year: 2025, Runtime: 115, Language: "en", Overview: "The last crossing before the bridge opens.", Digital: "2025-12-02", Status: "Released", Cert: "12A"},
	{ID: 812013, IMDb: "tt9120130", Title: "Kite Season", Year: 2026, Runtime: 99, Language: "en", Overview: "A beach town waits for the wind.", Digital: "2026-11-23", Status: "Released", Cert: "PG"},
	// v0.3.2: a 40-character title, for a title page's hero on a phone.
	// Quiet: in no list, so no row changes. Its words are no other fixture
	// title's, so a search for one of those never finds it.
	{ID: LongTitleID, IMDb: "tt9120200", Title: "The Extraordinary Voyage of Gannet Gorse", Year: 2023, Runtime: 131, Language: "en",
		Overview: "The road goes on past the end of the map.", Digital: "2023-08-01", Status: "Released", Quiet: true},
}

// LongTitleID is the fake TMDB's id of the film with a 40-character title.
const LongTitleID = 812020

// HeldUpID is a quiet film whose only release is a sample (cmd/stayarrwhile
// fakes), so its import is always held up: v0.3.3 follows that one download
// across Home, the tray, Activity, Requests and its page.
const HeldUpID = 812030

// AskFirstID (item 122: a member reads a film before asking for it) and
// OnDiskID (item 105: a film on disk, not in the library, that Plex has)
// are quiet films no other spec touches. Those two specs used Saltmarsh,
// which phase 6 asks for and approves: when the whole suite shares one
// server (tools\media.ps1, v0.4.3), Saltmarsh was in the library by then.
const (
	AskFirstID = 812031
	OnDiskID   = 812032
	// LeftoverID is a quiet film with one release of its own (cmd/stayarrwhile
	// fakes): the browser test of "Left in the download folder" adds it,
	// lets it import, and has the fake client forget its torrent, so its
	// folder is left behind. No other spec touches it.
	LeftoverID = 812033
)

func init() {
	// The Lanternfall films (collection 5003): quiet, like the long title.
	for i, t := range []string{"Lanternfall", "Lanternfall: The Long Night", "Lanternfall: Morning"} {
		Films = append(Films, Film{ID: 812021 + i, IMDb: fmt.Sprintf("tt91202%d0", i+1), Title: t, Year: 2021 + i, Runtime: 104 + i*7,
			Language: "en", Overview: "The breakwater light goes out, and a town waits for morning.", Digital: fmt.Sprintf("%d-09-14", 2021+i),
			Status: "Released", Quiet: true})
	}
	Films = append(Films, Film{ID: HeldUpID, IMDb: "tt9120300", Title: "Tinplate Coble", Year: 2024, Runtime: 97, Language: "en",
		Overview: "A boat built from biscuit tins sets out to sea.", Digital: "2024-06-11", Status: "Released", Quiet: true})
	// Their words are no other fixture title's, so each is found only by its own search.
	Films = append(Films,
		Film{ID: LeftoverID, IMDb: "tt9120330", Title: "Cormorant Tally", Year: 2025, Runtime: 91, Language: "en",
			Overview: "Two keepers count the birds on a rock, and disagree.", Digital: "2025-05-20", Status: "Released", Quiet: true},
		Film{ID: AskFirstID, IMDb: "tt9120310", Title: "Puffin Ledger", Year: 2025, Runtime: 93, Language: "en",
			Overview: "A count of every puffin on the cliff, and the one that is missing.", Digital: "2025-07-02", Status: "Released", Quiet: true},
		Film{ID: OnDiskID, IMDb: "tt9120320", Title: "Oyster Almanac", Year: 2026, Runtime: 108, Language: "en",
			Overview: "Tides, weather and the oyster beds, kept for forty years.", Digital: "2026-03-18", Status: "Released", Quiet: true})
}

// TMDB is a fake TMDB API. Key is the only accepted API key.
type TMDB struct {
	*httptest.Server
	Key      string
	Films    []Film
	Shows    []Show
	mu       sync.Mutex
	Calls    int
	failWith int
	// data guards Films and Shows while a request reads them (SetSeason
	// changes them).
	data sync.RWMutex
}

// SetSeason gives a show's season new episodes (TMDB renumbering them) on
// this fake only. The fixtures are shared by every test, so they are
// copied, never changed in place: a test that changed Undertow's season 1
// in place gave the tests running beside it 15 episodes.
func (t *TMDB) SetSeason(showID, season int, eps []Ep) {
	t.data.Lock()
	defer t.data.Unlock()
	shows := append([]Show(nil), t.Shows...)
	for i := range shows {
		if shows[i].ID != showID {
			continue
		}
		seasons := append([]Season(nil), shows[i].Seasons...)
		for j := range seasons {
			if seasons[j].Number == season {
				seasons[j].Episodes = append([]Ep(nil), eps...)
			}
		}
		shows[i].Seasons = seasons
	}
	t.Shows = shows
}

// AddFilm adds a film to this fake only (a remake of a fixture's title,
// say), copying the shared fixtures as SetSeason does.
func (t *TMDB) AddFilm(f Film) {
	t.data.Lock()
	defer t.data.Unlock()
	t.Films = append(append([]Film(nil), t.Films...), f)
}

// CallCount is how many calls reached the fake.
func (t *TMDB) CallCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Calls
}

// SetFailWith makes every call answer this HTTP status (0 = healthy).
func (t *TMDB) SetFailWith(status int) {
	t.mu.Lock()
	t.failWith = status
	t.mu.Unlock()
}

// NewTMDB starts a fake TMDB serving Films.
func NewTMDB(key string, addr ...string) *TMDB {
	t := &TMDB{Key: key, Films: Films, Shows: Shows}
	t.Server = newServer(http.HandlerFunc(t.serve), addr)
	return t
}

func certOr(c, def string) string {
	if c == "" {
		return def
	}
	return c
}

func (t *TMDB) serve(w http.ResponseWriter, r *http.Request) {
	t.mu.Lock()
	t.Calls++
	fail := t.failWith
	t.mu.Unlock()
	if fail != 0 {
		w.WriteHeader(fail)
		return
	}
	t.data.RLock()
	defer t.data.RUnlock()
	key := r.URL.Query().Get("api_key")
	if key == "" {
		key = strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	if key != t.Key {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"status_code":7,"status_message":"Invalid API key: You must be granted a valid key."}`))
		return
	}
	p := strings.TrimPrefix(r.URL.Path, "/3")
	w.Header().Set("Content-Type", "application/json")
	if t.serveLists(w, r, p) {
		return
	}
	switch {
	case p == "/configuration":
		_, _ = w.Write([]byte(`{"images":{"base_url":"http://image.tmdb.org/t/p/"}}`))
	case p == "/search/movie":
		q := strings.ToLower(r.URL.Query().Get("query"))
		year, _ := strconv.Atoi(r.URL.Query().Get("year"))
		var res []map[string]any
		for _, f := range t.Films {
			if strings.Contains(strings.ToLower(f.Title), q) && (year == 0 || f.Year == year) {
				m := t.movieJSON(f)
				res = append(res, m)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": nonNil(res)})
	case strings.HasPrefix(p, "/find/"):
		id := strings.TrimPrefix(p, "/find/")
		var res, tv []map[string]any
		for _, f := range t.Films {
			if f.IMDb == id {
				res = append(res, t.movieJSON(f))
			}
		}
		for _, sh := range t.Shows {
			if sh.IMDb == id || strconv.Itoa(sh.TVDbID) == id {
				tv = append(tv, sh.resultJSON())
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"movie_results": nonNil(res), "tv_results": nonNil(tv)})
	case strings.HasPrefix(p, "/collection/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(p, "/collection/"))
		for _, c := range Collections {
			if c.ID != id {
				continue
			}
			m := c.summaryJSON()
			m["overview"] = c.Overview
			var parts []map[string]any
			for i, pid := range c.Parts {
				for _, f := range t.Films {
					if f.ID == pid {
						parts = append(parts, t.filmListItem(f, i, true))
					}
				}
			}
			m["parts"] = nonNil(parts)
			_ = json.NewEncoder(w).Encode(m)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status_code":34,"status_message":"The resource you requested could not be found."}`))
	case strings.HasPrefix(p, "/person/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(p, "/person/"))
		t.servePerson(w, id)
	case strings.HasPrefix(p, "/movie/"):
		id, _ := strconv.Atoi(strings.TrimPrefix(p, "/movie/"))
		for _, f := range t.Films {
			if f.ID == id {
				m := t.movieJSON(f)
				titleExtras(m, r.URL.Query().Get("append_to_response"), f.ID, false, f.Title)
				_ = json.NewEncoder(w).Encode(m)
				return
			}
		}
		if extrasOnly(w, r.URL.Query().Get("append_to_response"), id, false) {
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status_code":34,"status_message":"The resource you requested could not be found."}`))
	default:
		if !t.serveTV(w, r, p) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status_code":34,"status_message":"The resource you requested could not be found."}`))
		}
	}
}

func nonNil(s []map[string]any) []map[string]any {
	if s == nil {
		return []map[string]any{}
	}
	return s
}

// --- Torrents ---

// TorrentFile is a file inside a fake torrent.
type TorrentFile struct {
	Path string
	Size int64
	// Content, when set, is written instead of filler (synthetic audio for
	// music, phase 8); Size is then len(Content).
	Content []byte
}

// MakeTorrent builds a bencoded single- or multi-file .torrent and returns
// it with its info hash.
func MakeTorrent(name string, files []TorrentFile) ([]byte, string) {
	return makeTorrent(name, files, false)
}

// MakePrivateTorrent is MakeTorrent with the info dictionary's "private"
// flag set, as a private tracker's torrents have (BEP 27).
func MakePrivateTorrent(name string, files []TorrentFile) ([]byte, string) {
	return makeTorrent(name, files, true)
}

func makeTorrent(name string, files []TorrentFile, private bool) ([]byte, string) {
	var info bytes.Buffer
	bstr := func(b *bytes.Buffer, s string) { fmt.Fprintf(b, "%d:%s", len(s), s) }
	info.WriteString("d")
	if len(files) == 1 && files[0].Path == "" {
		bstr(&info, "length")
		fmt.Fprintf(&info, "i%de", files[0].Size)
	} else {
		bstr(&info, "files")
		info.WriteString("l")
		for _, f := range files {
			info.WriteString("d")
			bstr(&info, "length")
			fmt.Fprintf(&info, "i%de", f.Size)
			bstr(&info, "path")
			info.WriteString("l")
			for _, part := range strings.Split(f.Path, "/") {
				bstr(&info, part)
			}
			info.WriteString("e")
			info.WriteString("e")
		}
		info.WriteString("e")
	}
	bstr(&info, "name")
	bstr(&info, name)
	bstr(&info, "piece length")
	info.WriteString("i262144e")
	bstr(&info, "pieces")
	bstr(&info, strings.Repeat("x", 20))
	if private {
		bstr(&info, "private")
		info.WriteString("i1e")
	}
	info.WriteString("e")
	sum := sha1.Sum(info.Bytes()) //nolint:gosec // see import
	var out bytes.Buffer
	out.WriteString("d")
	bstr(&out, "announce")
	bstr(&out, "http://tracker.invalid/announce")
	bstr(&out, "info")
	out.Write(info.Bytes())
	out.WriteString("e")
	return out.Bytes(), hex.EncodeToString(sum[:])
}

// --- Indexer ---

// Release is a fake indexer result.
type Release struct {
	Title   string
	Size    int64 // reported size
	Age     time.Duration
	Seeders int
	Grabs   int
	TMDbID  int
	IMDbID  string
	TVDbID  int
	// Category is the Newznab category (0: 5040 for names with episode
	// numbering, else 2045).
	Category int
	// Files written to disk when the download "finishes" (paths relative to
	// the download's folder). Defaults to one video named after Title.
	Files []TorrentFile
	// Private serves a private torrent (its info dictionary says so).
	Private bool
}

// Indexer is a fake Newznab or Torznab indexer.
type Indexer struct {
	*httptest.Server
	Torznab  bool
	APIKey   string
	Releases []Release
	mu       sync.Mutex
	Queries  []string
	// FailWith makes every call return this HTTP status (0 = healthy).
	FailWith int
	// Delay holds every answer this long (a slow indexer).
	Delay time.Duration
	// CapsXML replaces the capabilities answer (nil = the default).
	CapsXML string
	// FailSearchWith fails every call after the first capabilities answer
	// (so the indexer can be added) with this status, with Retry-After
	// from RetryAfter (default 60 s): a rate-limited indexer.
	FailSearchWith int
	RetryAfter     func() time.Duration
	capsServed     bool
	// Now dates releases (publish = Now - Age); nil means the wall clock.
	Now func() time.Time
	// Hidden releases aren't listed yet (index → hidden), so a test can
	// make one "appear" in the feed later.
	Hidden map[int]bool
	// SeasonPacksOnly makes a season search (season, no episode) list only
	// packs, as public sites searched for "Show S01" often do (v0.2.5).
	SeasonPacksOnly bool
	// hangNext and failNext act on the next search calls (not caps or
	// downloads): hang until the caller gives up, or answer failStatus.
	hangNext   int
	failNext   int
	failStatus int
	gone       map[int]bool
}

// HangNext makes the next n searches hang until the caller gives up (a
// site that took the request and never answered).
func (ix *Indexer) HangNext(n int) {
	ix.mu.Lock()
	ix.hangNext = n
	ix.mu.Unlock()
}

// FailNextWith makes the next n searches answer status (no Retry-After).
func (ix *Indexer) FailNextWith(n, status int) {
	ix.mu.Lock()
	ix.failNext, ix.failStatus = n, status
	ix.mu.Unlock()
}

// NewIndexer starts a fake indexer.
func NewIndexer(torznab bool, key string, releases []Release, addr ...string) *Indexer {
	ix := &Indexer{Torznab: torznab, APIKey: key, Releases: releases}
	ix.Server = newServer(http.HandlerFunc(ix.serve), addr)
	return ix
}

// FilesFor returns the files a release downloads as.
func FilesFor(r Release) []TorrentFile {
	if len(r.Files) > 0 {
		return r.Files
	}
	return []TorrentFile{{Path: r.Title + ".mkv", Size: 2 << 20}}
}

func (ix *Indexer) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/_fake/files" {
		// A release's files with the SHA-256 of the bytes the fake clients
		// write (phase 8: tests check imports leave them untouched).
		type file struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
		}
		files := []file{}
		for _, rel := range ix.Releases {
			if rel.Title != r.URL.Query().Get("title") {
				continue
			}
			for _, f := range FilesFor(rel) {
				if f.Content != nil {
					sum := sha256.Sum256(f.Content)
					files = append(files, file{f.Path, hex.EncodeToString(sum[:])})
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(files)
		return
	}
	ix.mu.Lock()
	ix.Queries = append(ix.Queries, r.URL.RawQuery)
	fail := ix.FailWith
	delay := ix.Delay
	ix.mu.Unlock()
	if delay > 0 {
		select {
		case <-time.After(delay):
		case <-r.Context().Done():
			return
		}
	}
	if fail != 0 {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(fail)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/download/") {
		ix.download(w, r)
		return
	}
	q := r.URL.Query()
	ix.mu.Lock()
	failSearch, retry := ix.FailSearchWith, ix.RetryAfter
	firstCaps := q.Get("t") == "caps" && !ix.capsServed
	if firstCaps {
		ix.capsServed = true
	}
	ix.mu.Unlock()
	hang, failNow := false, 0
	if q.Get("t") != "caps" {
		ix.mu.Lock()
		switch {
		case ix.hangNext > 0:
			ix.hangNext--
			hang = true
		case ix.failNext > 0:
			ix.failNext--
			failNow = ix.failStatus
		}
		ix.mu.Unlock()
	}
	if hang {
		<-r.Context().Done()
		return
	}
	if failNow != 0 {
		w.WriteHeader(failNow)
		return
	}
	if failSearch != 0 && !firstCaps {
		ra := 60 * time.Second
		if retry != nil {
			ra = retry()
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(ra/time.Second)))
		w.WriteHeader(failSearch)
		return
	}
	if q.Get("apikey") != ix.APIKey {
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><error code="100" description="Incorrect user credentials"/>`))
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml")
	switch q.Get("t") {
	case "caps":
		if ix.CapsXML != "" {
			_, _ = w.Write([]byte(ix.CapsXML))
			return
		}
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><caps><server title="Fake"/><limits max="100" default="100"/>` +
			`<searching><search available="yes" supportedParams="q"/><tv-search available="yes" supportedParams="q,season,ep"/>` +
			`<movie-search available="yes" supportedParams="q,imdbid,tmdbid"/><music-search available="yes" supportedParams="q,artist,album"/></searching>` +
			`<categories><category id="2000" name="Movies"><subcat id="2040" name="Movies/HD"/><subcat id="2045" name="Movies/UHD"/></category>` +
			`<category id="5000" name="TV"><subcat id="5040" name="TV/HD"/><subcat id="5070" name="TV/Anime"/></category>` +
			`<category id="3000" name="Audio"><subcat id="3010" name="Audio/MP3"/><subcat id="3040" name="Audio/Lossless"/></category></categories></caps>`))
	default:
		ix.search(w, r)
	}
}

func (ix *Indexer) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	type attr struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	}
	type item struct {
		Title    string `xml:"title"`
		GUID     string `xml:"guid"`
		Link     string `xml:"link"`
		Comments string `xml:"comments"`
		PubDate  string `xml:"pubDate"`
		Size     int64  `xml:"size"`
		Attrs    []attr `xml:"newznab:attr"`
	}
	ns := "newznab"
	if ix.Torznab {
		ns = "torznab"
	}
	// Links point back at the host the caller used (as a real indexer's
	// do), not at the bind address, which may be 0.0.0.0 or [::].
	base := ix.URL
	if r.Host != "" {
		base = "http://" + r.Host
	}
	var items []item
	term := strings.ToLower(q.Get("q"))
	tmdb, _ := strconv.Atoi(q.Get("tmdbid"))
	tvdb, _ := strconv.Atoi(q.Get("tvdbid"))
	now := time.Now()
	ix.mu.Lock()
	if ix.Now != nil {
		now = ix.Now()
	}
	hidden := map[int]bool{}
	for k, v := range ix.Hidden {
		hidden[k] = v
	}
	packsOnly := ix.SeasonPacksOnly && q.Get("t") == "tvsearch" && q.Get("season") != "" && q.Get("ep") == ""
	ix.mu.Unlock()
	for i, rel := range ix.Releases {
		if hidden[i] {
			continue
		}
		if term != "" && !strings.Contains(strings.ToLower(strings.ReplaceAll(rel.Title, ".", " ")), strings.Fields(term)[0]) {
			continue
		}
		if tmdb != 0 && rel.TMDbID != 0 && rel.TMDbID != tmdb {
			continue
		}
		if tvdb != 0 && rel.TVDbID != 0 && rel.TVDbID != tvdb {
			continue
		}
		if q.Get("t") == "tvsearch" && !tvMatch(rel.Title, q.Get("season"), q.Get("ep")) {
			continue
		}
		if packsOnly && singleEpisode.MatchString(rel.Title) {
			continue
		}
		// Music (phase 8): t=music by artist and album, in audio categories.
		if q.Get("t") == "music" && (!musicCategory(categoryOf(rel)) || !musicMatch(rel.Title, q.Get("artist"), q.Get("album"))) {
			continue
		}
		if q.Get("t") == "movie" && musicCategory(categoryOf(rel)) {
			continue
		}
		if q.Get("t") == "search" && q.Get("cat") != "" && !catsInclude(q.Get("cat"), categoryOf(rel)) {
			continue
		}
		// A film search never answers with TV, nor a TV search with films.
		if (q.Get("t") == "movie" && categoryOf(rel) >= 5000) || (q.Get("t") == "tvsearch" && categoryOf(rel) < 5000) {
			continue
		}
		it := item{
			Title: rel.Title, GUID: fmt.Sprintf("%s/details/%d", ix.URL, i), Link: fmt.Sprintf("%s/download/%d?apikey=%s", base, i, ix.APIKey),
			Comments: fmt.Sprintf("%s/details/%d", base, i), PubDate: now.Add(-rel.Age).UTC().Format(time.RFC1123Z), Size: rel.Size,
		}
		it.Attrs = append(it.Attrs, attr{"size", strconv.FormatInt(rel.Size, 10)}, attr{"category", strconv.Itoa(categoryOf(rel))})
		if rel.TVDbID != 0 {
			it.Attrs = append(it.Attrs, attr{"tvdbid", strconv.Itoa(rel.TVDbID)})
		}
		if ix.Torznab {
			it.Attrs = append(it.Attrs, attr{"seeders", strconv.Itoa(rel.Seeders)}, attr{"peers", strconv.Itoa(rel.Seeders + 3)})
		} else {
			it.Attrs = append(it.Attrs, attr{"grabs", strconv.Itoa(rel.Grabs)})
		}
		if rel.TMDbID != 0 {
			it.Attrs = append(it.Attrs, attr{"tmdbid", strconv.Itoa(rel.TMDbID)})
		}
		items = append(items, it)
	}
	var buf bytes.Buffer
	buf.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><title>Fake</title>`)
	for _, it := range items {
		b, _ := xml.Marshal(it)
		s := strings.ReplaceAll(string(b), "<newznab:attr", "<"+ns+":attr")
		s = strings.ReplaceAll(s, "</newznab:attr>", "</"+ns+":attr>")
		buf.WriteString(s)
	}
	buf.WriteString(`</channel></rss>`)
	_, _ = w.Write(buf.Bytes())
}

func (ix *Indexer) download(w http.ResponseWriter, r *http.Request) {
	i, err := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/download/"))
	if err != nil || i < 0 || i >= len(ix.Releases) || r.URL.Query().Get("apikey") != ix.APIKey {
		http.NotFound(w, r)
		return
	}
	ix.mu.Lock()
	gone := ix.gone[i]
	ix.mu.Unlock()
	if gone {
		// The site lists it but won't hand it over (taken down, say).
		http.NotFound(w, r)
		return
	}
	rel := ix.Releases[i]
	if ix.Torznab {
		files := FilesFor(rel)
		data, _ := makeTorrent(rel.Title, files, rel.Private)
		w.Header().Set("Content-Type", "application/x-bittorrent")
		w.Header().Set("Content-Disposition", `attachment; filename="`+rel.Title+`.torrent"`)
		_, _ = w.Write(data)
		return
	}
	w.Header().Set("Content-Type", "application/x-nzb")
	_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><nzb xmlns="http://www.newzbin.com/DTD/2003/nzb"><head><meta type="name">%s</meta></head><file subject="%s"><segments><segment bytes="1" number="1">x@fake</segment></segments></file></nzb>`, rel.Title, rel.Title)
}

// Release returns release i (for assertions).
func (ix *Indexer) Release(i int) Release { return ix.Releases[i] }

// --- Download clients ---

type job struct {
	id       string
	name     string
	category string
	files    []TorrentFile
	size     int64
	polls    int
	done     bool
	written  bool
	// writing: a poll is writing its files, without the lock (item 85).
	writing bool
	paused  bool
	// save is the torrent's save path and dir where its files are now
	// (the incomplete folder until the move, then save).
	save, dir string
	// moveLeft counts the polls the move to save still takes (-1: none
	// started).
	moveLeft int
	// stopped means seeding has stopped (a ratio or time limit was
	// reached): qBittorrent 5.x reports "stoppedUP".
	stopped bool
	// private: the .torrent's info dictionary says so (BEP 27).
	private bool
	// flat: a multi-file torrent added under NoSubfolder, whose files sit
	// straight in dir and whose content_path is dir itself.
	flat bool
}

// since52 says whether the fake answers as qBittorrent 5.2.0 or later:
// Login52, or a Version from v5.2 on.
func (q *QBit) since52() bool {
	if q.Login52 {
		return true
	}
	var major, minor int
	if _, err := fmt.Sscanf(q.Version, "v%d.%d", &major, &minor); err != nil {
		return false
	}
	return major > 5 || (major == 5 && minor >= 2)
}

// Stuck holds a torrent where it is (F8's stalled rescue): it stops
// advancing and reports State ("metaDL", "stalledDL", "downloading"), Seeds
// and Speed (bytes a second) as given.
type Stuck struct {
	State string
	Seeds int
	Speed int64
}

// Stick holds the torrent called name (added now or later) as s; Unstick
// lets it go on.
func (q *QBit) Stick(name string, s Stuck) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stuck == nil {
		q.stuck = map[string]Stuck{}
	}
	q.stuck[name] = s
}

// Unstick lets a torrent held by Stick go on.
func (q *QBit) Unstick(name string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	delete(q.stuck, name)
}

// QBit is a fake qBittorrent WebUI v2. Each torrents/info call advances
// every torrent by Step (0–1); a finished torrent's files are written under
// SaveDir/<name>/… (or SaveDir/<file> for a single file).
type QBit struct {
	*httptest.Server
	Username, Password string
	SaveDir            string
	Step               float64
	// CookieName is the session cookie's name: "SID" (the default) up to
	// qBittorrent 5.1, "QBT_SID_<port>" from 5.2.0.
	CookieName string
	// Version is what /api/v2/app/version answers (default v5.1.0).
	Version string
	// NoCookie makes a successful sign-in send no session cookie at all.
	NoCookie bool
	// Login52 answers sign-in the 5.2.0+ way: 204 with no body on success,
	// 401 on a wrong user name or password (before: 200 "Ok." / "Fails.").
	Login52 bool
	// DownloadDir, when set, is "Keep incomplete torrents in": a torrent's
	// files sit there until it finishes, then qBittorrent moves them to the
	// save path. Like the real thing (src/base/bittorrent/torrentimpl.cpp:
	// contentPath() is built from actualStorageLocation(), libtorrent's
	// current save_path; serialize_torrent.cpp reports download_path and
	// save_path from the settings), content_path follows the files, and
	// progress stays 1 while they move.
	DownloadDir string
	// MovePolls is how many torrents/info calls that move takes: the first
	// reports "stalledUP" (finished, move not started yet), the rest
	// "moving", all with content_path still in DownloadDir. 0 moves at once.
	MovePolls int
	// ReportPath turns a folder on this machine into the path qBittorrent
	// reports, e.g. a Windows "C:\Users\…" path StayArrwhile can't see
	// without a mapping. nil reports folders as they are.
	ReportPath func(dir string) string
	// NoSubfolder is Options › Downloads › Torrent content layout "Don't
	// create subfolder" (audit C1-2): a multi-file torrent's files go
	// straight into the save folder, and, as in the real one
	// (TorrentImpl::contentPath falls back to the storage location when
	// the files have no common root folder), its content_path is the save
	// folder itself. Torrents added while it is set keep that layout.
	NoSubfolder bool
	// AddStopped is Options › Downloads › "Do not start the download
	// automatically": a torrent added without saying otherwise starts
	// stopped. As in the real one (torrentscontroller.cpp addAction),
	// qBittorrent 5 reads the add's "stopped" field and earlier versions
	// "paused", each ignoring the other (audit C1-3).
	AddStopped bool
	// ShareLimit is the global share limit (Options › BitTorrent), as the
	// preferences report it: max_ratio_enabled, max_ratio,
	// max_seeding_time_enabled, max_seeding_time (minutes),
	// max_inactive_seeding_time_enabled, max_inactive_seeding_time and
	// max_ratio_act (0 stop, 1 remove, 2 super seeding, 3 remove with files).
	// Unset keys are left out, as when none is set (item 113).
	ShareLimit map[string]any
	// RefuseAdds turns every torrent down as qBittorrent does one it won't
	// take (a broken file): "Fails.", and it isn't listed (item 163).
	RefuseAdds bool
	mu         sync.Mutex
	jobs       []*job
	infoCalls  int
	added      []string // every torrent ever added, removed ones too
	cats       map[string]bool
	Removed    []string
	// RemovedWithData lists the torrents removed with deleteFiles=true;
	// their files are deleted, as qBittorrent does.
	RemovedWithData []string
	// Content supplies a file's bytes by torrent name and path (the
	// indexer's ContentFor); nil writes filler.
	Content func(name, path string) []byte
	stuck   map[string]Stuck
	// forgotten are torrents dropped with their files kept (/_fake/forget).
	forgotten []*job
	// Interface is "Network interface" in qBittorrent's Advanced settings
	// ("" = any); Interfaces maps the interfaces it sees to their
	// addresses (F15's VPN guard).
	Interface  string
	Interfaces map[string][]string
}

// SetInterfaces changes the bound interface and the interfaces qBittorrent
// sees, under the fake's lock (a VPN going down drops its interface).
func (q *QBit) SetInterfaces(bound string, ifaces map[string][]string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.Interface, q.Interfaces = bound, ifaces
}

// Paused lists the torrents (by name) that are paused now.
func (q *QBit) Paused() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []string
	for _, j := range q.jobs {
		if j.paused {
			out = append(out, j.name)
		}
	}
	return out
}

// ContentFor returns the synthetic bytes of a release's file (nil = filler),
// for the fake clients to write.
func (ix *Indexer) ContentFor(name, path string) []byte {
	for _, r := range ix.Releases {
		if r.Title != name {
			continue
		}
		for _, f := range FilesFor(r) {
			if f.Path == path {
				return f.Content
			}
		}
	}
	return nil
}

// NewQBit starts a fake qBittorrent.
func NewQBit(user, pass, saveDir string, addr ...string) *QBit {
	q := &QBit{Username: user, Password: pass, SaveDir: saveDir, Step: 0.34, cats: map[string]bool{}}
	q.Server = newServer(http.HandlerFunc(q.serve), addr)
	return q
}

func (q *QBit) serve(w http.ResponseWriter, r *http.Request) {
	q.mu.Lock()
	defer q.mu.Unlock()
	// The e2e suite and the README pictures steer the fake (v0.4.0):
	// POST /_fake/stick?name=…&state=stalledDL&seeds=0 holds a torrent,
	// /_fake/unstick?name=… lets it go, and
	// /_fake/interfaces?bound=wg0&up=wg0,eth0 sets what it is bound to and
	// the interfaces it sees (each with one address).
	// /_fake/forget?name=… drops a torrent and keeps its files, as
	// qBittorrent's share limit does when it removes one by itself, and
	// /_fake/remember?name=… brings it back.
	if strings.HasPrefix(r.URL.Path, "/_fake/") && r.Method == http.MethodPost {
		v := r.URL.Query()
		switch r.URL.Path {
		case "/_fake/forget":
			keep := q.jobs[:0]
			found := false
			for _, j := range q.jobs {
				if j.name == v.Get("name") {
					q.forgotten = append(q.forgotten, j)
					found = true
					continue
				}
				keep = append(keep, j)
			}
			q.jobs = keep
			if !found {
				w.WriteHeader(http.StatusNotFound)
				return
			}
		case "/_fake/remember":
			keep := q.forgotten[:0]
			for _, j := range q.forgotten {
				if j.name == v.Get("name") {
					q.jobs = append(q.jobs, j)
					continue
				}
				keep = append(keep, j)
			}
			q.forgotten = keep
		case "/_fake/stick":
			if q.stuck == nil {
				q.stuck = map[string]Stuck{}
			}
			seeds, _ := strconv.Atoi(v.Get("seeds"))
			speed, _ := strconv.ParseInt(v.Get("speed"), 10, 64)
			q.stuck[v.Get("name")] = Stuck{State: v.Get("state"), Seeds: seeds, Speed: speed}
		case "/_fake/unstick":
			delete(q.stuck, v.Get("name"))
		case "/_fake/interfaces":
			q.Interface = v.Get("bound")
			q.Interfaces = map[string][]string{}
			for i, n := range strings.Split(v.Get("up"), ",") {
				if n != "" {
					q.Interfaces[n] = []string{fmt.Sprintf("10.64.0.%d", i+2)}
				}
			}
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cookie := q.CookieName
	if cookie == "" {
		cookie = "SID"
	}
	if r.URL.Path == "/api/v2/auth/login" {
		_ = r.ParseForm()
		if r.Form.Get("username") != q.Username || r.Form.Get("password") != q.Password {
			if q.Login52 {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("Fails."))
			return
		}
		if !q.NoCookie {
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: "fake-session", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
		}
		if q.Login52 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte("Ok."))
		return
	}
	if c, err := r.Cookie(cookie); err != nil || c.Value != "fake-session" {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/api/v2/app/version":
		v := q.Version
		if v == "" {
			v = "v5.1.0"
		}
		_, _ = w.Write([]byte(v))
	case "/api/v2/app/preferences":
		// The keys qBittorrent's preferencesAction sets
		// (src/webui/api/appcontroller.cpp), as it reports them.
		prefs := map[string]any{
			"save_path": q.report(q.SaveDir), "temp_path_enabled": q.DownloadDir != "", "temp_path": q.report(q.DownloadDir),
			"current_network_interface": q.Interface,
		}
		for k, v := range q.ShareLimit {
			prefs[k] = v
		}
		_ = json.NewEncoder(w).Encode(prefs)
	case "/api/v2/app/networkInterfaceList":
		out := []map[string]string{{"name": "Any interface", "value": ""}}
		names := make([]string, 0, len(q.Interfaces))
		for n := range q.Interfaces {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, map[string]string{"name": n, "value": n})
		}
		_ = json.NewEncoder(w).Encode(out)
	case "/api/v2/app/networkInterfaceAddressList":
		addrs := q.Interfaces[r.URL.Query().Get("iface")]
		if addrs == nil {
			addrs = []string{}
		}
		_ = json.NewEncoder(w).Encode(addrs)
	case "/api/v2/torrents/categories":
		out := map[string]any{}
		for c := range q.cats {
			out[c] = map[string]string{"name": c, "savePath": ""}
		}
		_ = json.NewEncoder(w).Encode(out)
	case "/api/v2/torrents/createCategory":
		_ = r.ParseForm()
		// A category that's there already is a 409 Conflict, "Unable to
		// create category" (createCategoryAction): the fake took it again.
		if q.cats[r.Form.Get("category")] {
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte("Unable to create category"))
			return
		}
		q.cats[r.Form.Get("category")] = true
	case "/api/v2/torrents/add":
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if q.RefuseAdds {
			_, _ = w.Write([]byte("Fails."))
			return
		}
		fh, _, err := r.FormFile("torrents")
		if err != nil {
			_, _ = w.Write([]byte("Fails."))
			return
		}
		data, _ := io.ReadAll(fh)
		name, files := parseTorrent(data)
		sum := infoHash(data)
		var size int64
		for _, f := range files {
			size += f.Size
		}
		// A torrent already there, in any category, adds nothing: qBittorrent
		// up to 5.1 answers 200 "Fails." (torrentscontroller.cpp addAction at
		// release-5.0.0), 5.2.0 and later 409 Conflict. The fake answered 409
		// as 5.1 too (F35 stage 2, strict fakes).
		if q.has(sum) {
			if q.since52() {
				w.WriteHeader(http.StatusConflict)
			}
			_, _ = w.Write([]byte("Fails."))
			return
		}
		dir := q.SaveDir
		if q.DownloadDir != "" {
			dir = q.DownloadDir
		}
		stopped, field := q.AddStopped, "stopped"
		if strings.HasPrefix(q.Version, "v4") {
			field = "paused"
		}
		if v := r.FormValue(field); v != "" {
			stopped = v == "true"
		}
		q.jobs = append(q.jobs, &job{id: sum, name: name, category: r.FormValue("category"), files: files, size: size,
			save: q.SaveDir, dir: dir, moveLeft: -1, private: bytes.Contains(data, []byte("7:privatei1e")), flat: q.NoSubfolder && multiFile(files),
			paused: stopped})
		q.added = append(q.added, name)
		_, _ = w.Write([]byte("Ok."))
	case "/api/v2/torrents/info":
		q.infoCalls++
		cat := r.URL.Query().Get("category")
		hashes := r.URL.Query().Get("hashes")
		listed := func(j *job) bool {
			return (cat == "" || j.category == cat) && (hashes == "" || strings.EqualFold(j.id, hashes))
		}
		// The torrents this poll finishes have their files written without
		// the lock, so a big finish never stalls every other call (field
		// notes item 85). Meanwhile other calls see them at 99.9%.
		var finishing []*job
		for _, j := range q.jobs {
			_, held := q.stuck[j.name]
			if listed(j) && !j.paused && !held && !j.written && !j.writing && float64(j.polls+1)*q.Step >= 1 {
				j.writing = true
				finishing = append(finishing, j)
			}
		}
		if len(finishing) > 0 {
			type task struct {
				j         *job
				dir, name string
				files     []TorrentFile
			}
			tasks := make([]task, 0, len(finishing))
			for _, j := range finishing {
				tasks = append(tasks, task{j, j.dir, j.name, append([]TorrentFile(nil), j.files...)})
			}
			content := q.Content
			q.mu.Unlock()
			for _, t := range tasks {
				writeTorrent(t.dir, t.name, t.j.flat, t.files, content)
			}
			q.mu.Lock()
			for _, t := range tasks {
				t.j.written, t.j.writing = true, false
			}
		}
		var out []map[string]any
		for _, j := range q.jobs {
			if !listed(j) {
				continue
			}
			stuck, held := q.stuck[j.name]
			if !j.paused && !held {
				j.polls++
			}
			progress := float64(j.polls) * q.Step
			if j.writing {
				progress = 0.999 // another call is writing its files
			}
			state := "downloading"
			seeds, speed := 12, int64(18_200_000)
			if held && progress < 1 {
				state, seeds, speed = stuck.State, stuck.Seeds, stuck.Speed
			}
			if progress >= 1 {
				progress = 1
				j.done = true
				q.write(j)
				state = "uploading"
				if j.stopped {
					state = "stoppedUP"
				}
				if j.dir != j.save {
					// Finished in the incomplete folder: the move to the save path.
					if j.moveLeft < 0 {
						j.moveLeft = q.MovePolls
					}
					switch {
					case j.moveLeft == 0:
						q.move(j, j.save)
					case j.moveLeft == q.MovePolls && q.MovePolls > 1:
						state = "stalledUP" // finished; the move isn't queued yet
						j.moveLeft--
					default:
						state = "moving"
						j.moveLeft--
					}
				}
			}
			switch {
			case j.paused && !j.done:
				state = "stoppedDL"
			case j.paused:
				// A finished torrent that was paused or stopped reads the
				// same as one whose seeding limit stopped it: "stoppedUP"
				// (qBittorrent 5.x; "pausedUP" before). Audit R2-2: the fake
				// used to keep saying "uploading", which hid the VPN guard's
				// pause being read as seeding done.
				state = "stoppedUP"
			}
			downloadPath := ""
			if q.DownloadDir != "" {
				downloadPath = q.report(q.DownloadDir)
			}
			out = append(out, map[string]any{
				"hash": j.id, "name": j.name, "size": j.size, "total_size": j.size, "progress": progress,
				"dlspeed": speed, "eta": 48, "state": state, "category": j.category, "save_path": q.report(j.save),
				"download_path": downloadPath, "content_path": q.report(j.root()),
				"amount_left": int64(float64(j.size) * (1 - progress)), "num_seeds": seeds, "num_complete": seeds,
				"private": j.private,
			})
		}
		if out == nil {
			out = []map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(out)
	case "/api/v2/torrents/stop", "/api/v2/torrents/pause", "/api/v2/torrents/start", "/api/v2/torrents/resume":
		_ = r.ParseForm()
		for _, j := range q.jobs {
			if slices.Contains(strings.Split(r.Form.Get("hashes"), "|"), j.id) || r.Form.Get("hashes") == "all" {
				j.paused = strings.HasSuffix(r.URL.Path, "stop") || strings.HasSuffix(r.URL.Path, "pause")
			}
		}
	case "/api/v2/torrents/delete":
		_ = r.ParseForm()
		hash := r.Form.Get("hashes")
		q.Removed = append(q.Removed, hash)
		keep := q.jobs[:0]
		for _, j := range q.jobs {
			if j.id != hash {
				keep = append(keep, j)
				continue
			}
			if r.Form.Get("deleteFiles") == "true" {
				q.RemovedWithData = append(q.RemovedWithData, hash)
				j.removeFiles()
			}
		}
		q.jobs = keep
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (q *QBit) report(dir string) string {
	if q.ReportPath != nil {
		return q.ReportPath(dir)
	}
	return dir
}

// move moves a torrent's files to dir (qBittorrent's own move when a
// torrent finishes, or "Set location").
func (q *QBit) move(j *job, dir string) {
	from, to := filepath.Join(j.dir, j.name), filepath.Join(dir, j.name)
	switch {
	case j.written && j.flat && j.dir != dir:
		for _, f := range j.files {
			to := filepath.Join(dir, filepath.FromSlash(f.Path))
			_ = os.MkdirAll(filepath.Dir(to), 0o755)
			_ = os.Rename(filepath.Join(j.dir, filepath.FromSlash(f.Path)), to)
		}
	case j.written && from != to:
		_ = os.MkdirAll(dir, 0o755)
		_ = os.Rename(from, to)
	}
	j.dir, j.save, j.moveLeft = dir, dir, 0
}

// Configure changes the fake's settings while it serves (SaveDir,
// DownloadDir, MovePolls, ReportPath, …), under its lock.
func (q *QBit) Configure(f func(q *QBit)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	f(q)
}

// SetLocation moves a torrent's files to dir and makes it the torrent's
// save path, like "Set location" in qBittorrent.
func (q *QBit) SetLocation(name, dir string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.name == name {
			q.move(j, dir)
		}
	}
}

// StopSeeding stops a finished torrent, as qBittorrent does when its ratio
// or seeding-time limit is reached ("stoppedUP" from 5.0, "pausedUP"
// before).
func (q *QBit) StopSeeding(name string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.name == name {
			j.stopped = true
		}
	}
}

// Drop removes a torrent and its files as qBittorrent does by itself (a
// share limit with "Remove torrent and its files"; item 113).
func (q *QBit) Drop(name string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	keep := q.jobs[:0]
	for _, j := range q.jobs {
		if j.name != name {
			keep = append(keep, j)
			continue
		}
		j.removeFiles()
	}
	q.jobs = keep
}

// Has reports whether qBittorrent still lists a torrent.
func (q *QBit) Has(name string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		if j.name == name {
			return true
		}
	}
	return false
}

// write materialises a finished torrent's files (once) where the torrent
// keeps them now.
func (q *QBit) write(j *job) {
	if j.written || j.writing {
		return
	}
	j.written = true
	writeTorrent(j.dir, j.name, j.flat, j.files, q.Content)
}

func writeContent(p string, b []byte) {
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, b, 0o644) //nolint:gosec // test fixture
}

func musicCategory(c int) bool { return c >= 3000 && c < 4000 }

func catsInclude(list string, c int) bool {
	for _, x := range strings.Split(list, ",") {
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		if n == c || (n%1000 == 0 && c/1000 == n/1000) {
			return true
		}
	}
	return false
}

// musicMatch is a music search's filter: every word of artist and album
// appears in the release name.
func musicMatch(title, artist, album string) bool {
	t := strings.ToLower(strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(title))
	for _, w := range strings.Fields(strings.ToLower(artist + " " + album)) {
		w = strings.Trim(w, "()[]&,")
		if w == "" || w == "the" || w == "and" {
			continue
		}
		if !strings.Contains(t, w) {
			return false
		}
	}
	return true
}

// bigFile is the size from which the fake writes only a file's first 64 KB
// and sets its length, leaving the rest unwritten (it reads as zeros; no
// tail write, which would make NTFS fill the gap): real sizes (the
// showcase's 15 GB re-grabs) cost no time (item 85). The file is marked
// sparse first, so they cost no disk either: on NTFS, setting the length of
// a file that isn't sparse reserves the whole size.
const bigFile = 8 << 20

func writeFile(p string, size int64) {
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	fh, err := os.Create(p)
	if err != nil {
		return
	}
	chunk := bytes.Repeat([]byte{0x5a}, 64<<10)
	if size >= bigFile {
		markSparse(fh)
		_, _ = fh.Write(chunk)
		_ = fh.Truncate(size)
		_ = fh.Close()
		return
	}
	for left := size; left > 0; {
		n := min(left, int64(len(chunk)))
		_, _ = fh.Write(chunk[:n])
		left -= n
	}
	_ = fh.Close()
}

// InfoCalls is how many times the queue was listed (torrents/info): one or
// more per poll, so a test can wait for "the poller has looked again"
// instead of sleeping.
func (q *QBit) InfoCalls() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.infoCalls
}

// Added lists the names of torrents added so far.
func (q *QBit) Added() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.added) == 0 {
		return nil
	}
	out := append([]string{}, q.added...)
	sort.Strings(out)
	return out
}

// parseTorrent extracts the name and files of a fake torrent (MakeTorrent's
// own layout is enough here).
func parseTorrent(data []byte) (string, []TorrentFile) {
	s := string(data)
	readStr := func(i int) (string, int) {
		j := strings.IndexByte(s[i:], ':')
		n, _ := strconv.Atoi(s[i : i+j])
		start := i + j + 1
		return s[start : start+n], start + n
	}
	name := ""
	if k := strings.Index(s, "4:name"); k >= 0 {
		name, _ = readStr(k + len("4:name"))
	}
	var files []TorrentFile
	if k := strings.Index(s, "5:filesl"); k >= 0 {
		i := k + len("5:filesl")
		for s[i] == 'd' {
			i += len("d6:length") + 1
			e := strings.IndexByte(s[i:], 'e')
			size, _ := strconv.ParseInt(s[i:i+e], 10, 64)
			i += e + 1
			i += len("4:pathl")
			var parts []string
			for s[i] != 'e' {
				var p string
				p, i = readStr(i)
				parts = append(parts, p)
			}
			i += 2 // "ee"
			files = append(files, TorrentFile{Path: strings.Join(parts, "/"), Size: size})
		}
	} else if k := strings.Index(s, "6:lengthi"); k >= 0 {
		i := k + len("6:lengthi")
		e := strings.IndexByte(s[i:], 'e')
		size, _ := strconv.ParseInt(s[i:i+e], 10, 64)
		files = []TorrentFile{{Path: "", Size: size}}
	}
	return name, files
}

func infoHash(data []byte) string {
	s := string(data)
	k := strings.Index(s, "4:info")
	if k < 0 {
		return ""
	}
	info := data[k+len("4:info") : len(data)-1]
	sum := sha1.Sum(info) //nolint:gosec // see import
	return hex.EncodeToString(sum[:])
}

// SAB is a fake SABnzbd. Each queue call advances jobs by Step; finished
// jobs move to history with files written under CompleteDir/<name>/.
type SAB struct {
	*httptest.Server
	APIKey      string
	CompleteDir string
	Step        float64
	mu          sync.Mutex
	jobs        []*job
	seq         int
	// Files maps an NZB title to the files it unpacks to (default: one video).
	Files map[string][]TorrentFile
	// Cats are SABnzbd's categories (Config › Categories). As in the real
	// one (misc.py cat_to_opts), an add's category is lower-cased and one it
	// doesn't know is filed under "*", the default (audit C1-1). NewSAB
	// sets a stock install's plus StayArrwhile's defaults.
	Cats []string
}

// NewSAB starts a fake SABnzbd.
func NewSAB(key, completeDir string, addr ...string) *SAB {
	s := &SAB{APIKey: key, CompleteDir: completeDir, Step: 0.5, Files: map[string][]TorrentFile{},
		Cats: []string{"*", "movies", "tv", "audio", "software", "stayarr-films", "stayarr-tv", "stayarr-music"}}
	s.Server = newServer(http.HandlerFunc(s.serve), addr)
	return s
}

func (s *SAB) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := r.URL.Query()
	w.Header().Set("Content-Type", "application/json")
	if q.Get("apikey") != s.APIKey {
		_, _ = w.Write([]byte(`{"status":false,"error":"API Key Incorrect"}`))
		return
	}
	switch q.Get("mode") {
	case "version":
		_, _ = w.Write([]byte(`{"version":"4.4.1"}`))
	case "get_cats":
		_ = json.NewEncoder(w).Encode(map[string]any{"categories": s.Cats})
	case "addfile":
		_ = r.ParseMultipartForm(32 << 20)
		name := q.Get("nzbname")
		files := s.Files[name]
		if files == nil {
			files = []TorrentFile{{Path: name + ".mkv", Size: 2 << 20}}
		}
		s.seq++
		id := fmt.Sprintf("SABnzbd_nzo_%04d", s.seq)
		var size int64
		for _, f := range files {
			size += f.Size
		}
		cat := strings.ToLower(q.Get("cat"))
		if !slices.Contains(s.Cats, cat) {
			cat = "*"
		}
		s.jobs = append(s.jobs, &job{id: id, name: name, category: cat, files: files, size: size})
		_ = json.NewEncoder(w).Encode(map[string]any{"status": true, "nzo_ids": []string{id}})
	case "queue":
		switch q.Get("name") {
		case "delete":
			_, _ = w.Write([]byte(`{"status":true}`))
			return
		case "pause", "resume":
			for _, j := range s.jobs {
				if j.id == q.Get("value") {
					j.paused = q.Get("name") == "pause"
				}
			}
			_, _ = w.Write([]byte(`{"status":true}`))
			return
		}
		var slots []map[string]any
		for _, j := range s.jobs {
			if j.done {
				continue
			}
			if !j.paused {
				j.polls++
			}
			p := float64(j.polls) * s.Step
			if p >= 1 {
				j.done = true
				for _, f := range j.files {
					p := filepath.Join(s.CompleteDir, j.name, filepath.FromSlash(f.Path))
					if f.Content != nil {
						writeContent(p, f.Content)
						continue
					}
					writeFile(p, f.Size)
				}
				continue
			}
			mb := float64(j.size) / (1 << 20)
			slots = append(slots, map[string]any{
				"nzo_id": j.id, "filename": j.name, "cat": j.category, "mb": fmt.Sprintf("%.2f", mb),
				"mbleft": fmt.Sprintf("%.2f", mb*(1-p)), "percentage": fmt.Sprintf("%d", int(p*100)), "status": map[bool]string{true: "Paused", false: "Downloading"}[j.paused], "timeleft": "0:00:12",
			})
		}
		if slots == nil {
			slots = []map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"queue": map[string]any{"paused": false, "kbpersec": "24576", "slots": slots}})
	case "history":
		if q.Get("name") == "delete" {
			// As the real one (api.py _api_history_delete): the job leaves
			// the history, and del_files removes only its incomplete
			// folder; the finished one stays (audit C1-4).
			keep := s.jobs[:0]
			for _, j := range s.jobs {
				if j.id != q.Get("value") || !j.done {
					keep = append(keep, j)
				}
			}
			s.jobs = keep
			_, _ = w.Write([]byte(`{"status":true}`))
			return
		}
		var slots []map[string]any
		for _, j := range s.jobs {
			if !j.done || (q.Get("category") != "" && j.category != q.Get("category")) {
				continue
			}
			slots = append(slots, map[string]any{
				"nzo_id": j.id, "name": j.name, "category": j.category, "status": "Completed",
				"storage": filepath.ToSlash(filepath.Join(s.CompleteDir, j.name)), "bytes": j.size, "fail_message": "",
			})
		}
		if slots == nil {
			slots = []map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"history": map[string]any{"slots": slots}})
	default:
		_, _ = w.Write([]byte(`{"status":false,"error":"not implemented"}`))
	}
}

// newServer starts h on a random loopback port, or on addr[0] when given
// (the dev "fakes" command uses fixed ports).
func newServer(h http.Handler, addr []string) *httptest.Server {
	if len(addr) == 0 || addr[0] == "" {
		return httptest.NewServer(h)
	}
	s := httptest.NewUnstartedServer(h)
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", addr[0])
	if err != nil {
		panic(fmt.Sprintf("testfakes: listen on %s: %v", addr[0], err))
	}
	_ = s.Listener.Close()
	s.Listener = ln
	s.Start()
	return s
}

// Set changes how the fake fails or how slow it is (safe while serving).
func (ix *Indexer) Set(failWith int, delay time.Duration) {
	ix.mu.Lock()
	ix.FailWith, ix.Delay = failWith, delay
	ix.mu.Unlock()
}

// QueryCount is how many requests the fake has answered.
func (ix *Indexer) QueryCount() int {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	return len(ix.Queries)
}

// QueryLog is a copy of every request's query string so far.
func (ix *Indexer) QueryLog() []string {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	return append([]string(nil), ix.Queries...)
}

// Handler is the fake's handler, to serve it behind another (a Challenge).
func (ix *Indexer) Handler() http.Handler { return http.HandlerFunc(ix.serve) }

// Gone makes the releases at these indexes listed but not handed over:
// their downloads answer 404 (item 157 D-1).
func (ix *Indexer) Gone(gone map[int]bool) {
	ix.mu.Lock()
	ix.gone = gone
	ix.mu.Unlock()
}

// Hide sets which releases aren't listed (index → hidden; nil lists all).
// Safe while the fake is serving, unlike writing Hidden directly.
func (ix *Indexer) Hide(hidden map[int]bool) {
	ix.mu.Lock()
	ix.Hidden = hidden
	ix.mu.Unlock()
}

// RateLimit makes every search answer 429 with Retry-After d (0 = healthy
// again); safe while serving.
func (ix *Indexer) RateLimit(d time.Duration) {
	ix.mu.Lock()
	defer ix.mu.Unlock()
	if d == 0 {
		ix.FailSearchWith, ix.RetryAfter = 0, nil
		return
	}
	ix.FailSearchWith, ix.RetryAfter = http.StatusTooManyRequests, func() time.Duration { return d }
}

func (q *QBit) has(hash string) bool {
	for _, j := range q.jobs {
		if strings.EqualFold(j.id, hash) {
			return true
		}
	}
	return false
}

// AddedElsewhere puts a torrent in the fake as if it was added outside
// StayArrwhile (by hand, or by an old Radarr) in category, so adding it
// again is refused: 200 "Fails." up to 5.1, 409 Conflict from 5.2.0
// (field notes item 59).
func (q *QBit) AddedElsewhere(data []byte, category string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	name, files := parseTorrent(data)
	var size int64
	for _, f := range files {
		size += f.Size
	}
	q.jobs = append(q.jobs, &job{id: infoHash(data), name: name, category: category, files: files, size: size,
		save: q.SaveDir, dir: q.SaveDir, moveLeft: -1, flat: q.NoSubfolder && multiFile(files)})
}

// SetRefuseAdds sets RefuseAdds while the fake serves.
func (q *QBit) SetRefuseAdds(on bool) {
	q.mu.Lock()
	q.RefuseAdds = on
	q.mu.Unlock()
}
