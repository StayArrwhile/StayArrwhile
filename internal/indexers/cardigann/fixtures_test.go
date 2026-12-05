package cardigann

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/encoding/charmap"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

var update = flag.Bool("update", false, "rewrite testdata/cardigann/fixtures/*/expect.json")

// The fixture clock: Friday 20 November 2026, 10:58 UTC.
var fixtureNow = time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC)

const root = "../../../testdata/cardigann"

func fixture(t *testing.T, id, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "fixtures", id, name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func loadDef(t *testing.T, id string) *Definition {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "definitions", id+".yml"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse(b)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return d
}

// site is a synthetic site: routes answer from fixtures and record what
// was asked.
type site struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []string
}

func (s *site) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.reqs...)
}

func newSite(t *testing.T, h http.HandlerFunc) *site {
	s := &site{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		s.mu.Lock()
		s.reqs = append(s.reqs, r.Method+" "+r.URL.RequestURI()+formSuffix(r))
		s.mu.Unlock()
		h(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func formSuffix(r *http.Request) string {
	if r.Method != http.MethodPost {
		return ""
	}
	return " " + r.PostForm.Encode()
}

func engineFor(t *testing.T, d *Definition, s *site, cfg map[string]string) *Engine {
	e := New(d, d.Name, s.URL, cfg, &http.Client{Timeout: 5 * time.Second})
	e.Now = func() time.Time { return fixtureNow }
	return e
}

// golden compares releases with expect.json (or writes it with -update).
func golden(t *testing.T, id, name string, rels []newznab.Release, base string) {
	t.Helper()
	type out struct {
		Title       string  `json:"title"`
		Link        string  `json:"link"`
		InfoURL     string  `json:"infoUrl,omitempty"`
		Magnet      string  `json:"magnet,omitempty"`
		InfoHash    string  `json:"infoHash,omitempty"`
		Size        int64   `json:"size"`
		Published   string  `json:"published"`
		Categories  []int   `json:"categories"`
		Seeders     int     `json:"seeders"`
		Peers       int     `json:"peers"`
		Grabs       int     `json:"grabs,omitempty"`
		IMDb        string  `json:"imdb,omitempty"`
		TVDb        int     `json:"tvdb,omitempty"`
		DownloadVol float64 `json:"downloadVolumeFactor"`
		UploadVol   float64 `json:"uploadVolumeFactor"`
		MinRatio    float64 `json:"minimumRatio,omitempty"`
	}
	got := make([]out, 0, len(rels))
	for _, r := range rels {
		strip := func(s string) string { return strings.ReplaceAll(s, base, "{site}") }
		got = append(got, out{Title: r.Title, Link: strip(r.Link), InfoURL: strip(r.InfoURL), Magnet: r.MagnetURL, InfoHash: r.InfoHash,
			Size: r.Size, Published: r.PublishDate.UTC().Format(time.RFC3339), Categories: r.Categories, Seeders: r.Seeders,
			Peers: r.Peers, Grabs: r.Grabs, IMDb: r.IMDbID, TVDb: r.TVDbID, DownloadVol: r.DownloadVol, UploadVol: r.UploadVol, MinRatio: r.MinRatio})
	}
	b, _ := json.MarshalIndent(got, "", "  ")
	path := filepath.Join(root, "fixtures", id, name)
	if *update {
		if err := os.WriteFile(path, append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if strings.TrimSpace(string(want)) != strings.TrimSpace(string(b)) {
		t.Errorf("%s/%s differs:\n got: %s\nwant: %s", id, name, b, want)
	}
}

func htmlOut(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func jsonOut(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

func TestFixtureLantern(t *testing.T) {
	d := loadDef(t, "lantern")
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/search/northlight/"), r.URL.Path == "/latest/":
			htmlOut(w, fixture(t, "lantern", "search.html"))
		case strings.HasPrefix(r.URL.Path, "/search/"):
			htmlOut(w, fixture(t, "lantern", "empty.html"))
		default:
			http.NotFound(w, r)
		}
	})
	e := engineFor(t, d, s, map[string]string{"sort": "seeders"})
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "northlight"})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "lantern", "expect.json", rels, s.URL)
	if got := s.asked(); got[0] != "GET /search/northlight/1/?sort=seeders" {
		t.Errorf("asked %v", got)
	}
	rels, err = e.Search(context.Background(), newznab.Query{Type: "search", Q: "nothing here"})
	if err != nil || len(rels) != 0 {
		t.Errorf("no results page: %v %v", rels, err)
	}
	// An empty search reads the latest page (the RSS feed and the test).
	if n, err := e.Test(context.Background()); err != nil || n != 3 {
		t.Errorf("test: %d %v", n, err)
	}
}

func TestFixtureTidepool(t *testing.T) {
	d := loadDef(t, "tidepool")
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/list.json" {
			http.NotFound(w, r)
			return
		}
		if q := r.URL.Query().Get("query_term"); q == "tt9100001" || q == "" {
			jsonOut(w, fixture(t, "tidepool", "list.json"))
			return
		}
		jsonOut(w, fixture(t, "tidepool", "none.json"))
	})
	e := engineFor(t, d, s, nil)
	if c := e.Caps(); !c.MovieSearch || !c.Supports("imdbid") || len(c.Categories) != 1 || c.Categories[0].ID != 2000 {
		t.Errorf("caps %+v", c)
	}
	rels, err := e.Search(context.Background(), newznab.Query{Type: "movie", IMDbID: "tt9100001", Categories: []int{2000}})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "tidepool", "expect.json", rels, s.URL)
	if got := s.asked(); !strings.Contains(got[0], "query_term=tt9100001") {
		t.Errorf("asked %v", got)
	}
	if rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "zzz"}); err != nil || len(rels) != 0 {
		t.Errorf("movie_count 0: %v %v", rels, err)
	}
}

func TestFixtureApiary(t *testing.T) {
	d := loadDef(t, "apiary")
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/q.php" && r.URL.Query().Get("q") == "kestrel":
			jsonOut(w, fixture(t, "apiary", "q.json"))
		case r.URL.Path == "/q.php":
			jsonOut(w, fixture(t, "apiary", "none.json"))
		case r.URL.Path == "/precompiled/top100.json":
			jsonOut(w, fixture(t, "apiary", "q.json"))
		default:
			http.NotFound(w, r)
		}
	})
	e := engineFor(t, d, s, nil)
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "kestrel", Categories: []int{2000}})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "apiary", "expect.json", rels, s.URL)
	if got := s.asked(); got[0] != "GET /q.php?cat=201%2C207&q=kestrel" {
		t.Errorf("asked %v", got)
	}
	if rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "nope"}); err != nil || len(rels) != 0 {
		t.Errorf("placeholder row: %v %v", rels, err)
	}
}

func TestFixtureSkiff(t *testing.T) {
	d := loadDef(t, "skiff")
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/browse.php":
			htmlOut(w, fixture(t, "skiff", "browse.html"))
		case "/t/wren-2025-1080p":
			htmlOut(w, fixture(t, "skiff", "details.html"))
		case "/dl/7781/Wren.2025.1080p.torrent":
			w.Header().Set("Content-Type", "application/x-bittorrent")
			w.Header().Set("Content-Disposition", `attachment; filename="Wren.2025.1080p.torrent"`)
			_, _ = w.Write([]byte("d8:announce0:e"))
		default:
			http.NotFound(w, r)
		}
	})
	e := engineFor(t, d, s, nil)
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "wren", Categories: []int{2000, 5000}})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "skiff", "expect.json", rels, s.URL)
	if got := s.asked(); got[0] != "GET /browse.php?cat=movies%3Bseries%3B&search=wren" {
		t.Errorf("asked %v", got)
	}
	data, name, magnet, err := e.Download(context.Background(), rels[0].Link)
	if err != nil || string(data) != "d8:announce0:e" || name != "Wren.2025.1080p.torrent" || magnet != "" {
		t.Errorf("download via details page: %q %q %q %v", data, name, magnet, err)
	}
}

func TestFixtureMarina(t *testing.T) {
	d := loadDef(t, "marina")
	var mu sync.Mutex
	sessions := map[string]bool{}
	expire := func() { mu.Lock(); sessions = map[string]bool{}; mu.Unlock() }
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		signedIn := false
		if c, err := r.Cookie("session"); err == nil {
			mu.Lock()
			signedIn = sessions[c.Value]
			mu.Unlock()
		}
		switch r.URL.Path {
		case "/takelogin.php":
			if r.PostForm.Get("username") == "harbourmaster" && r.PostForm.Get("password") == "s3cret" && r.PostForm.Get("keeplogged") == "1" {
				mu.Lock()
				sessions["sess-1"] = true
				mu.Unlock()
				http.SetCookie(w, &http.Cookie{Name: "session", Value: "sess-1", Path: "/"})
				http.Redirect(w, r, "/index.php", http.StatusFound)
				return
			}
			htmlOut(w, fixture(t, "marina", "login_failed.html"))
		case "/index.php", "/torrents.php":
			if !signedIn {
				http.Redirect(w, r, "/login.php", http.StatusFound)
				return
			}
			if r.URL.Path == "/index.php" {
				htmlOut(w, fixture(t, "marina", "index.html"))
				return
			}
			htmlOut(w, fixture(t, "marina", "torrents.html"))
		case "/login.php":
			htmlOut(w, fixture(t, "marina", "login.html"))
		default:
			http.NotFound(w, r)
		}
	})
	saved := ""
	e := engineFor(t, d, s, map[string]string{"username": "harbourmaster", "password": "s3cret", "freeleech": "false"})
	e.SaveSession = func(_ context.Context, c string) { saved = c }
	rels, err := e.Search(context.Background(), newznab.Query{Type: "movie", Q: "Northlight", IMDbID: "tt9100001", Categories: []int{2040, 2045}})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "marina", "expect.json", rels, s.URL)
	if saved != "session=sess-1" {
		t.Errorf("session saved %q", saved)
	}
	asked := s.asked()
	if !strings.HasPrefix(asked[0], "POST /takelogin.php keeplogged=1&password=s3cret&username=harbourmaster") {
		t.Errorf("login request %v", asked)
	}
	last := asked[len(asked)-1]
	if !strings.Contains(last, "imdb=9100001") || !strings.Contains(last, "&filter_cat[10]=1&filter_cat[11]=1") || !strings.Contains(last, "freeleech=&") {
		t.Errorf("search request %q", last)
	}
	// The site forgets the session: the engine signs in once more.
	expire()
	n := len(s.asked())
	if _, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "Northlight"}); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
	relog := false
	for _, a := range s.asked()[n:] {
		relog = relog || strings.HasPrefix(a, "POST /takelogin.php")
	}
	if !relog {
		t.Errorf("didn't sign in again: %v", s.asked()[n:])
	}
	// A wrong password is reported with the site's own words.
	bad := engineFor(t, d, s, map[string]string{"username": "harbourmaster", "password": "wrong"})
	_, err = bad.Search(context.Background(), newznab.Query{Type: "search", Q: "x"})
	var le *LoginError
	if !errors.As(err, &le) || le.Reason != "failed" || !strings.Contains(le.Msg, "Your username or password was incorrect.") {
		t.Errorf("bad password: %v", err)
	}
}

func TestFixtureQuay(t *testing.T) {
	d := loadDef(t, "quay")
	var posted string
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		ok := false
		if c, err := r.Cookie("q"); err == nil && c.Value == "ok" {
			ok = true
		}
		switch r.URL.Path {
		case "/account/login":
			htmlOut(w, fixture(t, "quay", "login.html"))
		case "/account/session":
			posted = r.PostForm.Encode()
			if r.PostForm.Get("csrf") == "tok-91b2" && r.PostForm.Get("nonce") == "n-7f3a" && r.PostForm.Get("pass") == "pw" {
				http.SetCookie(w, &http.Cookie{Name: "q", Value: "ok", Path: "/"})
				http.Redirect(w, r, "/account", http.StatusSeeOther)
				return
			}
			_, _ = w.Write([]byte(`<html><body><p class="flash error">Wrong details.</p></body></html>`))
		case "/account":
			if !ok {
				http.Redirect(w, r, "/account/login", http.StatusFound)
				return
			}
			htmlOut(w, fixture(t, "quay", "account.html"))
		case "/search":
			if !ok {
				http.Redirect(w, r, "/account/login", http.StatusFound)
				return
			}
			htmlOut(w, fixture(t, "quay", "search.html"))
		default:
			http.NotFound(w, r)
		}
	})
	e := engineFor(t, d, s, map[string]string{"username": "harbourmaster", "password": "pw"})
	rels, err := e.Search(context.Background(), newznab.Query{Type: "tvsearch", Q: "Undertow", Season: "2", Ep: "4", Categories: []int{5000}})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "quay", "expect.json", rels, s.URL)
	// The form's own fields come along: hidden token, checked box, selected option; not the unchecked one.
	if posted != "csrf=tok-91b2&lang=nl&nonce=n-7f3a&pass=pw&remember=1&user=harbourmaster" {
		t.Errorf("form post %q", posted)
	}
	if got := s.asked(); got[len(got)-1] != "GET /search?q=Undertow+S02E04&type=t" {
		t.Errorf("search %v", got)
	}
	bad := engineFor(t, d, s, map[string]string{"username": "x", "password": "nope"})
	_, err = bad.Search(context.Background(), newznab.Query{Type: "search"})
	var le *LoginError
	if !errors.As(err, &le) || !strings.Contains(le.Msg, "Wrong details.") {
		t.Errorf("bad sign-in: %v", err)
	}
}

func TestFixturePier(t *testing.T) {
	d := loadDef(t, "pier")
	valid := "uid=7; pass=abc123"
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		u, _ := r.Cookie("uid")
		p, _ := r.Cookie("pass")
		ok := u != nil && p != nil && u.Value+":"+p.Value == "7:abc123"
		if !ok && r.URL.Path != "/signin.php" {
			http.Redirect(w, r, "/signin.php", http.StatusFound)
			return
		}
		switch r.URL.Path {
		case "/my.php":
			htmlOut(w, fixture(t, "pier", "my.html"))
		case "/browse.php":
			htmlOut(w, fixture(t, "pier", "browse.html"))
		case "/signin.php":
			htmlOut(w, fixture(t, "pier", "signin.html"))
		default:
			http.NotFound(w, r)
		}
	})
	e := engineFor(t, d, s, map[string]string{"cookie": valid})
	rels, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "glass harbour"})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "pier", "expect.json", rels, s.URL)
	expired := engineFor(t, d, s, map[string]string{"cookie": "uid=7; pass=old"})
	_, err = expired.Search(context.Background(), newznab.Query{Type: "search", Q: "x"})
	var le *LoginError
	if !errors.As(err, &le) || le.Reason != "expired" || !strings.Contains(le.Msg, "login cookie no longer works") {
		t.Errorf("expired cookie: %v", err)
	}
	none := engineFor(t, d, s, nil)
	if _, err := none.Search(context.Background(), newznab.Query{Type: "search"}); !errors.As(err, &le) || le.Reason != "expired" {
		t.Errorf("no cookie: %v", err)
	}
}

func TestFixtureLockkeeperCaptcha(t *testing.T) {
	d := loadDef(t, "lockkeeper")
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login.php" && r.Method == http.MethodGet {
			htmlOut(w, fixture(t, "lockkeeper", "login.html"))
			return
		}
		t.Errorf("unexpected %s %s: a captcha page must stop the sign-in", r.Method, r.URL)
		http.NotFound(w, r)
	})
	e := engineFor(t, d, s, map[string]string{"username": "u", "password": "p"})
	_, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "x"})
	var le *LoginError
	if !errors.As(err, &le) || le.Reason != "captcha" || !strings.Contains(le.Msg, "captcha") || !strings.Contains(le.Msg, "cookie") {
		t.Errorf("captcha: %v", err)
	}
}

func TestFixtureEstuary(t *testing.T) {
	d := loadDef(t, "estuary")
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/films/":
			htmlOut(w, fixture(t, "estuary", "films.html"))
		case "/tv/":
			htmlOut(w, fixture(t, "estuary", "tv.html"))
		default:
			http.NotFound(w, r)
		}
	})
	e := engineFor(t, d, s, nil)
	// TV categories search only the TV page, with the site's 2x04 numbering.
	rels, err := e.Search(context.Background(), newznab.Query{Type: "tvsearch", Q: "Undertow", Season: "2", Ep: "4", Categories: []int{5040}})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.asked(); len(got) != 1 || got[0] != "GET /tv/?s=Undertow+2x04&cat[]=t2" {
		t.Errorf("asked %v", got)
	}
	// No category: both pages.
	all, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "harbour lights"})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "estuary", "expect.json", append(rels, all...), s.URL)
	if got := s.asked(); len(got) != 3 {
		t.Errorf("both paths: %v", got)
	}
}

func TestFixtureWharf(t *testing.T) {
	d := loadDef(t, "wharf")
	src := fixture(t, "wharf", "show.html")
	enc, err := charmap.Windows1252.NewEncoder().Bytes(src)
	if err != nil {
		t.Fatal(err)
	}
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/show/401001" || r.URL.Path == "/find" {
			w.Header().Set("Content-Type", "text/html; charset=windows-1252")
			_, _ = w.Write(enc)
			return
		}
		http.NotFound(w, r)
	})
	e := engineFor(t, d, s, map[string]string{"lang": "vf"})
	rels, err := e.Search(context.Background(), newznab.Query{Type: "tvsearch", TVDbID: 401001, Season: "2", Ep: "4", Categories: []int{5000}})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "wharf", "expect.json", rels, s.URL)
	if got := s.asked(); got[0] != "GET /show/401001?e=4&l=vf&q=&s=2" {
		t.Errorf("asked %v", got)
	}
	if _, err := e.Search(context.Background(), newznab.Query{Type: "tvsearch", Q: "Undertow", Season: "2", Ep: "4"}); err != nil {
		t.Fatal(err)
	}
	if got := s.asked(); got[1] != "GET /find?e=4&l=vf&q=Undertow+S02E04&s=2" {
		t.Errorf("by name %v", got)
	}
}

func TestFixtureBeacon(t *testing.T) {
	d := loadDef(t, "beacon")
	s := newSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			htmlOut(w, fixture(t, "beacon", "search.html"))
		case "/item/a1":
			htmlOut(w, fixture(t, "beacon", "item.html"))
		default:
			http.NotFound(w, r)
		}
	})
	e := engineFor(t, d, s, nil)
	if c := e.Caps(); !c.MusicSearch || len(c.MusicParams) != 3 {
		t.Errorf("caps %+v", c)
	}
	rels, err := e.Search(context.Background(), newznab.Query{Type: "music", Artist: "Moth & Lantern", Album: "Paper Tide"})
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "beacon", "expect.json", rels, s.URL)
	if got := s.asked(); got[0] != "GET /search?q=Moth+%26+Lantern+Paper+Tide" {
		t.Errorf("asked %v", got)
	}
	_, _, magnet, err := e.Download(context.Background(), rels[0].Link)
	if err != nil || magnet != "magnet:?xt=urn:btih:eeee000000000000000000000000000000000001&dn=Moth+%26+Lantern+-+Paper+Tide+%282026%29+%5BFLAC+24-96%5D" {
		t.Errorf("infohash magnet: %q %v", magnet, err)
	}
}

// Every fixture definition parses, and there are at least ten.
func TestFixtureDefinitionsLoad(t *testing.T) {
	lib := Load(shipped(t), filepath.Join(root, "definitions"))
	if len(lib.Problems) > 0 {
		t.Fatalf("problems: %+v", lib.Problems)
	}
	n := 0
	for _, d := range lib.List() {
		if d.Source == "user" {
			n++
		}
	}
	if n < 10 {
		t.Fatalf("%d fixture definitions, want ≥10", n)
	}
}
