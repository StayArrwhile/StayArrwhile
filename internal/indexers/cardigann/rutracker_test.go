package cardigann

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// StayArrwhile's own RuTracker definition (own/rutracker.yml), against a
// strict fake in the site's TorrentPier structure, serving windows-1251 as
// the site does (testdata/cardigann/fixtures/bundled/rutracker). Never the
// live site. It hasn't been checked against a signed-in account yet, so it
// stays hidden unless STAYARR_PREVIEW_INDEXERS names it.

// fakeRuTracker is the fake site. A search needs the session cookie its
// sign-in sets (or one pasted); captcha makes the sign-in answer with a
// captcha, as the site does when it doubts one.
type fakeRuTracker struct {
	*httptest.Server
	t       *testing.T
	mu      sync.Mutex
	captcha bool
	asked   []string
	words   []string // the search words, as the site read them
	signIns []url.Values
}

const rtSession = "bb_session=0-4242-invented"

func newFakeRuTracker(t *testing.T) *fakeRuTracker {
	f := &fakeRuTracker{t: t}
	f.Server = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *fakeRuTracker) page(w http.ResponseWriter, name string) {
	w.Header().Set("Content-Type", "text/html; charset=windows-1251")
	_, _ = w.Write([]byte(cp1251(f.t, string(bundledFixture(f.t, "rutracker", name)))))
}

func (f *fakeRuTracker) serve(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	f.asked = append(f.asked, r.Method+" "+r.URL.Path)
	captcha := f.captcha
	f.mu.Unlock()
	signedIn := false
	if c, err := r.Cookie("bb_session"); err == nil && "bb_session="+c.Value == rtSession {
		signedIn = true
	}
	switch {
	case r.URL.Path == "/forum/login.php" && r.Method == http.MethodGet:
		f.page(w, "login.html")
	case r.URL.Path == "/forum/login.php":
		f.mu.Lock()
		f.signIns = append(f.signIns, r.PostForm)
		f.mu.Unlock()
		if captcha || fromCP1251(f.t, r.PostForm.Get("login_password")) != "длинный пароль" {
			f.page(w, "login-captcha.html")
			return
		}
		name, value, _ := strings.Cut(rtSession, "=")
		http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/forum/"})
		f.page(w, "index.html")
	case !signedIn:
		f.page(w, "login.html") // the site sends a guest to its sign-in
	case r.URL.Path == "/forum/index.php":
		f.page(w, "index.html")
	case r.URL.Path == "/forum/tracker.php":
		nm := fromCP1251(f.t, r.URL.Query().Get("nm"))
		f.mu.Lock()
		f.words = append(f.words, nm)
		f.mu.Unlock()
		switch {
		case strings.Contains(nm, "Northern Arc"):
			f.page(w, "search.html")
		case strings.Contains(nm, "Toomany"):
			f.page(w, "toomany.html")
		default:
			f.page(w, "none.html")
		}
	case r.URL.Path == "/forum/dl.php" && r.URL.Query().Get("t") == "9100001":
		w.Header().Set("Content-Type", "application/x-bittorrent")
		w.Header().Set("Content-Disposition", `attachment; filename="[rutracker].t9100001.torrent"`)
		_, _ = w.Write([]byte("d8:announce30:http://tracker.invalid/announce4:infod4:name5:glass6:lengthi1eee"))
	case r.URL.Path == "/forum/dl.php":
		f.page(w, "deleted.html") // a deleted topic: a page, not a torrent
	default:
		http.NotFound(w, r)
	}
}

func ruTrackerEngine(t *testing.T, f *fakeRuTracker, cfg map[string]string) *Engine {
	t.Helper()
	t.Setenv(PreviewEnv, "rutracker")
	d := bundledDef(t, "rutracker")
	e := New(d, "RuTracker", f.URL+"/", cfg, f.Client())
	e.Now = func() time.Time { return fixtureNow }
	return e
}

func TestOwnRuTrackerIsHiddenUntilChecked(t *testing.T) {
	t.Setenv(PreviewEnv, "")
	if _, ok := Load(shipped(t), "").Get("rutracker"); ok {
		t.Fatal("RuTracker is listed, though nobody has checked it against the live site")
	}
	for _, v := range []string{"rutracker", "RuTracker", "yts, rutracker", "all"} {
		t.Setenv(PreviewEnv, v)
		if _, ok := Load(shipped(t), "").Get("rutracker"); !ok {
			t.Errorf("%s=%q: RuTracker isn't listed", PreviewEnv, v)
		}
	}
	if _, ok := Load(shipped(t), "").Get("ext-to"); !ok {
		t.Error("the other own definitions are listed whatever the setting")
	}
}

func TestOwnRuTracker(t *testing.T) {
	f := newFakeRuTracker(t)
	e := ruTrackerEngine(t, f, map[string]string{"username": "harbour_keeper", "password": "длинный пароль"})
	d := e.Def
	if d.Name != "RuTracker" || d.Encoding != "windows-1251" || d.RequestDelay != 2 || !d.TakesCookie() || d.Source != "bundled" ||
		len(d.Links) < 2 || d.Links[0] != "https://rutracker.org/" {
		t.Fatalf("definition = %+v", d)
	}
	ctx := context.Background()
	rels, err := e.Search(ctx, newznab.Query{Type: "music", Artist: "The Northern Arc", Album: "Кино", Categories: []int{3000}})
	if err != nil {
		t.Fatal(err)
	}
	// Signed in with the password, in windows-1251 as the site's form sends it.
	if len(f.signIns) != 1 || fromCP1251(t, f.signIns[0].Get("login_username")) != "harbour_keeper" ||
		fromCP1251(t, f.signIns[0].Get("login")) != "Вход" {
		t.Errorf("sign-ins: %v", f.signIns)
	}
	if len(f.words) != 1 || f.words[0] != "The Northern Arc Кино" {
		t.Errorf("the search words, as the site read them: %q", f.words)
	}
	if len(rels) != 5 {
		t.Fatalf("%d releases: %+v", len(rels), rels)
	}
	by := map[string]newznab.Release{}
	for _, r := range rels {
		by[r.Title] = r
	}
	gw := by["The Northern Arc - Glass Weather - 2022, FLAC (tracks+.cue), lossless"]
	if gw.Size != 412345678 || gw.Seeders != 12 || gw.Peers != 13 || gw.Grabs != 345 ||
		gw.Link != f.URL+"/forum/dl.php?t=9100001" || gw.InfoURL != f.URL+"/forum/viewtopic.php?t=9100001" ||
		!gw.PublishDate.Equal(time.Unix(1763600000, 0).UTC()) || gw.DownloadVol != 1 || gw.UploadVol != 1 {
		t.Errorf("Glass Weather: %+v", gw)
	}
	// Categories from the forum's name, else the release's title.
	for title, want := range map[string]int{
		"The Northern Arc - Glass Weather - 2022, FLAC (tracks+.cue), lossless":                  3040,
		"(Rock) [CD] The Northern Arc - Discography (2012-2024), MP3, 320 kbps":                  3010,
		"Северный Берег (Severny Bereg) - Стеклянная погода - 2019, FLAC (image+.cue), lossless": 3040,
		"Северный свет / Northlight (2024) BDRip 1080p":                                          2000,
		"Подводное течение / Undertow / Сезон: 2 / Серии: 1-8 из 8 (2025) WEB-DL 1080p":          5000,
	} {
		if c := by[title].Categories; len(c) == 0 || c[0] != want {
			t.Errorf("%s: categories %v, want %d", title, c, want)
		}
	}
	if d := by["(Rock) [CD] The Northern Arc - Discography (2012-2024), MP3, 320 kbps"]; d.Grabs != 1204 || d.Size != 1234567890 {
		t.Errorf("the discography: %+v", d)
	}

	// A grab: the .torrent from dl.php, with the session.
	data, name, magnet, err := e.Download(ctx, gw.Link)
	if err != nil || magnet != "" || name != "[rutracker].t9100001.torrent" || !strings.HasPrefix(string(data), "d8:announce") {
		t.Errorf("grab: %q %q %q %v", data, name, magnet, err)
	}
	// A deleted topic answers with a page: an error, never a torrent.
	if _, _, _, err := e.Download(ctx, f.URL+"/forum/dl.php?t=9100999"); err == nil {
		t.Error("a deleted topic's page was taken for a torrent")
	}
	// Nothing found: no rows, no error.
	if rels, err := e.Search(ctx, newznab.Query{Type: "search", Q: "Lighthouse Choir"}); err != nil || len(rels) != 0 {
		t.Errorf("nothing found: %v %v", rels, err)
	}
	// Asked too often: an error saying so, which rests the indexer.
	_, err = e.Search(ctx, newznab.Query{Type: "search", Q: "Toomany"})
	var sie *SiteError
	if !errors.As(err, &sie) || !sie.RateLimited() || !strings.Contains(err.Error(), "too many requests") {
		t.Errorf("too many requests: %v", err)
	}
}

// When the site answers the sign-in with a captcha, StayArrwhile asks for
// the cookie from the owner's browser, never answers it; with that cookie
// pasted, it searches without signing in.
func TestOwnRuTrackerCaptchaAsksForTheCookie(t *testing.T) {
	f := newFakeRuTracker(t)
	f.captcha = true
	e := ruTrackerEngine(t, f, map[string]string{"username": "harbour_keeper", "password": "длинный пароль"})
	_, err := e.Search(context.Background(), newznab.Query{Type: "search", Q: "The Northern Arc"})
	var le *LoginError
	if !errors.As(err, &le) || le.Reason != "captcha" || !strings.Contains(le.Msg, "cookie") {
		t.Fatalf("a captcha: %v", err)
	}
	pasted := ruTrackerEngine(t, f, map[string]string{"username": "harbour_keeper", "password": "длинный пароль"})
	pasted.Session = rtSession
	before := len(f.signIns)
	rels, err := pasted.Search(context.Background(), newznab.Query{Type: "search", Q: "The Northern Arc"})
	if err != nil || len(rels) != 5 {
		t.Fatalf("with the pasted cookie: %d releases, %v", len(rels), err)
	}
	if len(f.signIns) != before {
		t.Error("it signed in again though a cookie was pasted")
	}
}
