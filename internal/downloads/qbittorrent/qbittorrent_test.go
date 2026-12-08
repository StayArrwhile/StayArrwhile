package qbittorrent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// qBittorrent 5.2.0 changed sign-in twice over: the session cookie went
// from SID to QBT_SID_<port>, and a good sign-in answers 204 with no body
// (not 200 "Ok."), a bad one 401 (not 200 "Fails."). Missing either made a
// correct password look wrong.
func TestSignInKeepsWhicheverSessionCookieQBittorrentSends(t *testing.T) {
	cases := []struct {
		name, cookie, version string
		login52               bool
	}{
		{"qBittorrent 4.x and 5.0-5.1", "", "v5.1.4", false},
		{"qBittorrent 5.2+ on port 8888", "QBT_SID_8888", "v5.2.0", true},
		{"qBittorrent 5.2+ on the default port", "QBT_SID_8080", "v5.2.1", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			q := testfakes.NewQBit("admin", "s3cret", t.TempDir())
			defer q.Close()
			q.CookieName, q.Version, q.Login52 = tc.cookie, tc.version, tc.login52
			c := &Client{BaseURL: q.URL, Username: "admin", Password: "s3cret", HTTP: &http.Client{Timeout: 5 * time.Second}}
			ctx := context.Background()
			v, err := c.Test(ctx)
			if err != nil || v != tc.version {
				t.Fatalf("Test = %q, %v; want %s", v, err, tc.version)
			}
			// The session keeps working for later calls (categories, add, list).
			if err := c.ensureCategory(ctx, "stayarr-films"); err != nil {
				t.Fatalf("ensureCategory: %v", err)
			}
			if _, err := c.Items(ctx, "stayarr-films"); err != nil {
				t.Fatalf("Items: %v", err)
			}
		})
	}
}

func TestSignInErrorsSayWhatWentWrong(t *testing.T) {
	for _, login52 := range []bool{false, true} {
		q := testfakes.NewQBit("admin", "s3cret", t.TempDir())
		q.Login52 = login52
		httpc := &http.Client{Timeout: 5 * time.Second}

		wrong := &Client{BaseURL: q.URL, Username: "admin", Password: "nope", HTTP: httpc}
		if _, err := wrong.Test(context.Background()); !errors.Is(err, ErrAuth) {
			t.Fatalf("login52=%v, wrong password: %v; want ErrAuth", login52, err)
		}

		q.NoCookie = true
		right := &Client{BaseURL: q.URL, Username: "admin", Password: "s3cret", HTTP: httpc}
		if _, err := right.Test(context.Background()); !errors.Is(err, ErrNoSession) {
			t.Fatalf("login52=%v, no session cookie: %v; want ErrNoSession (not a wrong-password message)", login52, err)
		}
		q.Close()
	}
}

func TestInfoHashMatchesFake(t *testing.T) {
	data, want := testfakes.MakeTorrent("Northlight.2024.2160p", []testfakes.TorrentFile{{Path: "a/b.mkv", Size: 10}, {Path: "c.nfo", Size: 2}})
	got, err := InfoHash(data)
	if err != nil || got != want {
		t.Fatalf("InfoHash = %s, %v; want %s", got, err, want)
	}
	for _, bad := range [][]byte{nil, []byte("x"), []byte("d4:infoi1"), []byte("d99999999:x")} {
		if _, err := InfoHash(bad); err == nil {
			t.Errorf("InfoHash(%q) should fail", bad)
		}
	}
	if h := HashFromMagnet("magnet:?xt=urn:btih:ABCDEF0123456789ABCDEF0123456789ABCDEF01&dn=x"); h != "abcdef0123456789abcdef0123456789abcdef01" {
		t.Errorf("magnet hash %q", h)
	}
}

// qBittorrent reads each line of its links as a link of its own and fetches
// an http one itself, so a "magnet" with a second line would have it fetch
// whatever that line names: only one line is a magnet, and Add refuses the
// rest before anything is sent.
func TestAMagnetIsOneLine(t *testing.T) {
	const m = "magnet:?xt=urn:btih:1111111111111111111111111111111111111111&dn=Northlight"
	for s, want := range map[string]bool{
		m: true,
		"MAGNET:?xt=urn:btih:1111111111111111111111111111111111111111": true,
		m + "\nhttp://192.0.2.10/x":                                    false,
		m + "\r\nhttp://192.0.2.10/x":                                  false,
		m + "\rhttp://192.0.2.10/x":                                    false,
		m + " http://192.0.2.10/x":                                     false,
		m + "\x00":                                                     false,
		"http://192.0.2.10/1.torrent":                                  false,
		"":                                                             false,
	} {
		if got := IsMagnet(s); got != want {
			t.Errorf("IsMagnet(%q) = %v, want %v", s, got, want)
		}
	}

	q := testfakes.NewQBit("admin", "s3cret", t.TempDir())
	t.Cleanup(q.Close)
	c := &Client{BaseURL: q.URL, Username: "admin", Password: "s3cret", HTTP: &http.Client{Timeout: 5 * time.Second}}
	if _, err := c.Add(context.Background(), client.Add{Title: "Northlight", URL: m + "\nhttp://192.0.2.10/x", Category: "films"}); err == nil {
		t.Fatal("Add took a magnet with a second line")
	}
	if items, err := c.Items(context.Background(), "films"); err != nil || len(items) != 0 {
		t.Fatalf("after a refused Add: %v %+v", err, items)
	}
}

// A torrent that has finished in qBittorrent's incomplete folder ("Keep
// incomplete torrents in") isn't ready: qBittorrent moves it to the save
// path next. Field notes item 12: the owner's albums were imported from
// C:\…\TORRENTS\INCOMPLETE before the move.
func TestFinishedInTheIncompleteFolderIsNotReady(t *testing.T) {
	cases := []struct {
		name                     string
		state, dl, save, content string
		want                     bool // still incomplete
	}{
		{"owner's layout, before the move", "stalledUP", `C:\Users\you\Downloads\TORRENTS\INCOMPLETE`, `M:\Media\Downloads`,
			`C:\Users\you\Downloads\TORRENTS\INCOMPLETE\stayarr-music\Fearless`, true},
		{"owner's layout, after the move", "stalledUP", `C:\Users\you\Downloads\TORRENTS\INCOMPLETE`, `M:\Media\Downloads`,
			`M:\Media\Downloads\stayarr-music\Fearless`, false},
		{"drive letters in another case", "uploading", `c:\users\you\downloads\torrents\incomplete`, `M:\Media\Downloads`,
			`C:\Users\you\Downloads\TORRENTS\INCOMPLETE\Film`, true},
		{"incomplete folder inside the save path", "uploading", "/downloads/incomplete", "/downloads", "/downloads/incomplete/Film", true},
		{"save path inside the incomplete folder", "uploading", "/downloads", "/downloads/complete", "/downloads/complete/Film", false},
		{"feature off", "uploading", "", "/downloads", "/downloads/Film", false},
		{"same folder", "uploading", "/downloads", "/downloads", "/downloads/Film", false},
		{"linux paths are case-sensitive", "uploading", "/Downloads/inc", "/downloads", "/downloads/inc/Film", false},
		{"a sibling with the same prefix", "uploading", "/data/inc", "/data/done", "/data/incoming/Film", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := stillIncomplete(torrent{State: c.state, DownloadPath: c.dl, SavePath: c.save, ContentPath: c.content, Progress: 1})
			if got != c.want {
				t.Fatalf("stillIncomplete = %v, want %v", got, c.want)
			}
		})
	}
}

// qBittorrent's "moving" state (TorrentState::Moving, serialised as
// "moving") keeps progress at 1 while the files move; that isn't complete.
func TestMovingIsNotComplete(t *testing.T) {
	incomplete, save := t.TempDir(), t.TempDir()
	q := testfakes.NewQBit("admin", "s3cret", save)
	defer q.Close()
	q.Configure(func(q *testfakes.QBit) { q.DownloadDir, q.MovePolls, q.Step = incomplete, 3, 1 })
	c := &Client{BaseURL: q.URL, Username: "admin", Password: "s3cret", HTTP: http.DefaultClient}
	data, _ := testfakes.MakeTorrent("Northlight.2024.1080p.BluRay.x264-SPARKS", []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.BluRay.x264-SPARKS.mkv", Size: 1 << 10}})
	ctx := context.Background()
	if _, err := c.Add(ctx, client.Add{Title: "Northlight", Data: data, FileName: "n.torrent", Category: "stayarr-films"}); err != nil {
		t.Fatal(err)
	}
	var states []client.State
	for range 4 {
		items, err := c.Items(ctx, "stayarr-films")
		if err != nil || len(items) != 1 {
			t.Fatalf("items = %v, %v", items, err)
		}
		states = append(states, items[0].State)
	}
	want := []client.State{client.Moving, client.Moving, client.Moving, client.Completed}
	if fmt.Sprint(states) != fmt.Sprint(want) {
		t.Fatalf("states = %v, want %v", states, want)
	}
}

// TestAddAnswered409 is field notes item 59: qBittorrent answers 409
// Conflict when the torrent is already in it. In our category it's ours to
// follow; in another it's client.InClient, and adding is never tried again.
func TestAddAnswered409(t *testing.T) {
	ctx := context.Background()
	files := []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.WEB-DL.mkv", Size: 1 << 20}}
	data, _ := testfakes.MakeTorrent("Northlight.2024.1080p.WEB-DL-FLUX", files)
	hash, err := InfoHash(data)
	if err != nil {
		t.Fatal(err)
	}
	add := client.Add{Title: "Northlight", Data: data, FileName: "n.torrent", Category: "stayarr-films"}
	newClient := func(q *testfakes.QBit) *Client {
		return &Client{BaseURL: q.URL, Username: "admin", Password: "s3cret", HTTP: &http.Client{Timeout: 5 * time.Second}}
	}

	t.Run("in our category: attach", func(t *testing.T) {
		q := testfakes.NewQBit("admin", "s3cret", t.TempDir())
		defer q.Close()
		q.AddedElsewhere(data, "stayarr-films")
		id, err := newClient(q).Add(ctx, add)
		if err != nil || id != hash {
			t.Fatalf("Add = %q, %v; want %s", id, err, hash)
		}
	})
	t.Run("in another category: say where", func(t *testing.T) {
		q := testfakes.NewQBit("admin", "s3cret", t.TempDir())
		defer q.Close()
		q.AddedElsewhere(data, "radarr")
		_, err := newClient(q).Add(ctx, add)
		var in *client.InClient
		if !errors.As(err, &in) || in.Category != "radarr" || in.ID != hash || in.Name != "Northlight.2024.1080p.WEB-DL-FLUX" {
			t.Fatalf("Add error = %v (%#v)", err, in)
		}
		if got := err.Error(); got != `it's already there, in the category "radarr"` {
			t.Fatalf("message %q", got)
		}
	})
	t.Run("added by hand, no category", func(t *testing.T) {
		q := testfakes.NewQBit("admin", "s3cret", t.TempDir())
		defer q.Close()
		q.AddedElsewhere(data, "")
		_, err := newClient(q).Add(ctx, add)
		var in *client.InClient
		if !errors.As(err, &in) || in.Category != "" || err.Error() != "it's already there, with no category" {
			t.Fatalf("Add error = %v", err)
		}
	})
	t.Run("a first add works", func(t *testing.T) {
		q := testfakes.NewQBit("admin", "s3cret", t.TempDir())
		defer q.Close()
		c := newClient(q)
		if id, err := c.Add(ctx, add); err != nil || id != hash {
			t.Fatalf("Add = %q, %v", id, err)
		}
		// The same add again (two searches at once): ours, so attach.
		if id, err := c.Add(ctx, add); err != nil || id != hash {
			t.Fatalf("second Add = %q, %v", id, err)
		}
	})
}

// TestIsPrivate reads BEP 27's flag from the info dictionary (v0.4.0, F8:
// "never for private trackers").
func TestIsPrivate(t *testing.T) {
	files := []testfakes.TorrentFile{{Path: "a.mkv", Size: 10}}
	pub, _ := testfakes.MakeTorrent("Northlight.2024", files)
	priv, _ := testfakes.MakePrivateTorrent("Northlight.2024", files)
	if IsPrivate(pub) || !IsPrivate(priv) {
		t.Fatalf("IsPrivate(public) = %v, IsPrivate(private) = %v", IsPrivate(pub), IsPrivate(priv))
	}
	// A "private" key outside the info dictionary doesn't count.
	if IsPrivate([]byte("d7:privatei1e4:infod4:name1:xee")) {
		t.Error("a top-level private key counted")
	}
	for _, bad := range [][]byte{nil, []byte("x"), []byte("d4:infod7:privatei1")} {
		if IsPrivate(bad) {
			t.Errorf("IsPrivate(%q) = true", bad)
		}
	}
}

// TestContentIsBaseFolder is audit C1-2: a content path that is the save
// (or incomplete) folder itself, as qBittorrent reports for several files
// under "Don't create subfolder", whatever the slashes or case on Windows.
func TestContentIsBaseFolder(t *testing.T) {
	for _, c := range []struct {
		content, save, dl string
		want              bool
	}{
		{"/downloads/stayarr-films", "/downloads/stayarr-films/", "", true},
		{`D:\Downloads\stayarr-films\`, "d:/downloads/stayarr-films", "", true},
		{"/downloads/incomplete", "/downloads/stayarr-films", "/downloads/incomplete", true},
		{"/downloads/stayarr-films/Northlight.2024.1080p", "/downloads/stayarr-films", "", false},
		{"/downloads/stayarr-films/Northlight.2024.1080p.mkv", "/downloads/stayarr-films", "", false},
		{"", "/downloads/stayarr-films", "", false},
	} {
		if got := contentIsBaseFolder(torrent{ContentPath: c.content, SavePath: c.save, DownloadPath: c.dl}); got != c.want {
			t.Errorf("content %q, save %q, incomplete %q: %v, want %v", c.content, c.save, c.dl, got, c.want)
		}
	}
}

// TestGrabStartsWhateverTheDefault is audit C1-3 (field notes item 135):
// with "Do not start the download automatically" on, qBittorrent 5 adds a
// torrent stopped unless the add's "stopped" field says otherwise, and the
// client sent only "paused" (what 4.x reads), so every grab sat stopped.
func TestGrabStartsWhateverTheDefault(t *testing.T) {
	for _, version := range []string{"v5.1.0", "v4.6.7"} {
		t.Run(version, func(t *testing.T) {
			q := testfakes.NewQBit("admin", "pw", t.TempDir())
			t.Cleanup(q.Close)
			q.Configure(func(q *testfakes.QBit) { q.Version, q.AddStopped = version, true })
			c := &Client{BaseURL: q.URL, Username: "admin", Password: "pw", HTTP: &http.Client{Timeout: 5 * time.Second}}
			data, _ := testfakes.MakeTorrent("Film.2024.1080p", []testfakes.TorrentFile{{Path: "Film.2024.1080p.mkv", Size: 1 << 20}})
			id, err := c.Add(context.Background(), client.Add{Title: "Film.2024.1080p", Data: data, FileName: "x.torrent", Category: "stayarr-films"})
			if err != nil {
				t.Fatal(err)
			}
			items, err := c.Items(context.Background(), "stayarr-films")
			if err != nil {
				t.Fatal(err)
			}
			for _, it := range items {
				if it.ID == id && it.State == client.Paused {
					t.Fatalf("the grab was added stopped (%s)", it.State)
				}
			}
		})
	}
}

// The first two grabs on a new install each find no category and create
// it: the second gets qBittorrent's 409 Conflict ("Unable to create
// category") for the one the first just made. That isn't a refusal of the
// grab; it failed the second, which waited 30 s for a retry.
func TestACategoryCreatedMeanwhileIsntAnError(t *testing.T) {
	q := testfakes.NewQBit("admin", "s3cret", t.TempDir())
	defer q.Close()
	httpc := &http.Client{Timeout: 5 * time.Second}
	ctx := context.Background()
	first := &Client{BaseURL: q.URL, Username: "admin", Password: "s3cret", HTTP: httpc}

	// The second grab read the categories just before the first made it.
	target, _ := url.Parse(q.URL)
	proxy := httputil.NewSingleHostReverseProxy(target)
	stale := true
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/torrents/categories" && stale {
			stale = false
			if err := first.ensureCategory(ctx, "stayarr-films"); err != nil {
				t.Errorf("the first grab's category: %v", err)
			}
			_, _ = w.Write([]byte("{}"))
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer front.Close()
	second := &Client{BaseURL: front.URL, Username: "admin", Password: "s3cret", HTTP: httpc}
	if err := second.ensureCategory(ctx, "stayarr-films"); err != nil {
		t.Fatalf("a category made meanwhile: %v", err)
	}
	// A name qBittorrent refuses is still an error.
	if err := first.ensureCategory(ctx, `films\new`); err == nil {
		t.Fatal("a category name qBittorrent refuses went through")
	}
}
