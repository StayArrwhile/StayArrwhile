package app_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

const tmdbKey = "0123456789abcdef0123456789abcdef"

// filmWorld is a booted app plus fake TMDB, indexers and clients, all on
// loopback with temp folders. Nothing real is touched.
type filmWorld struct {
	h         *harness
	c         *client
	tmdb      *testfakes.TMDB
	torznab   *testfakes.Indexer
	qbit      *testfakes.QBit
	media     string
	downloads string
	profiles  map[string]int64
}

var northlightReleases = []testfakes.Release{
	{Title: "Northlight.2024.1080p.BluRay.x264-SPARKS", Size: 12 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
	{Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 18 << 30, Age: 48 * time.Hour, Seeders: 60, TMDbID: 812001},
	{Title: "Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR", Size: 58 << 30, Age: 30 * time.Hour, Seeders: 40, TMDbID: 812001},
	{Title: "Northlight.2024.German.2160p.UHD.BluRay.x265-WeTeam", Size: 30 << 30, Age: 20 * time.Hour, Seeders: 15, TMDbID: 812001},
	{Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-NOSEED", Size: 17 << 30, Age: 10 * time.Hour, Seeders: 0, TMDbID: 812001},
}

func newFilmWorld(t *testing.T, releases []testfakes.Release, more func(*app.Options)) *filmWorld {
	t.Helper()
	dir := t.TempDir()
	w := &filmWorld{media: filepath.Join(dir, "media"), downloads: filepath.Join(dir, "media", "downloads"), profiles: map[string]int64{}}
	if err := os.MkdirAll(w.downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	w.tmdb = testfakes.NewTMDB(tmdbKey)
	t.Cleanup(w.tmdb.Close)
	img := testfakes.Images()
	t.Cleanup(img.Close)
	w.torznab = testfakes.NewIndexer(true, "ixkey-torznab", releases)
	t.Cleanup(w.torznab.Close)
	w.qbit = testfakes.NewQBit("admin", "qbit-secret-pass", w.downloads)
	t.Cleanup(w.qbit.Close)

	w.h = bootWith(t, dir, func(o *app.Options) {
		o.TMDBBaseURL = w.tmdb.URL + "/3"
		o.ImageBaseURL = img.URL
		o.PollActive = 40 * time.Millisecond
		o.FreeSpace = func(string) (int64, error) { return 2 << 40, nil } // 2 TB free
		if more != nil {
			more(o)
		}
	})
	w.c = w.h.client()
	createOwner(t, w.c)

	// Paths: one filesystem for media and downloads, so hardlinks work.
	var paths map[string]any
	expect(t, w.c.do("GET", "/api/v1/setup/paths", nil, &paths), http.StatusOK)
	in := map[string]any{
		"roots": []map[string]string{
			{"kind": "tv", "path": filepath.Join(w.media, "tv")},
			{"kind": "film", "path": filepath.Join(w.media, "films")},
			{"kind": "music", "path": filepath.Join(w.media, "music")},
		},
		"media": paths["media"], "createMissing": true,
	}
	expect(t, w.c.do("PUT", "/api/v1/setup/paths", in, nil), http.StatusOK)
	var mm map[string]any
	expect(t, w.c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
	s := mm["settings"].(map[string]any)
	s["sampleSizeMb"] = 1
	s["recycleBin"] = filepath.Join(w.media, ".recycle")
	expect(t, w.c.do("PUT", "/api/v1/settings/media-management", s, nil), http.StatusOK)

	// TMDB key (checked against the fake), indexer and client.
	var st map[string]any
	expect(t, w.c.do("PUT", "/api/v1/settings/tmdb", map[string]string{"apiKey": "wrong"}, nil), http.StatusUnprocessableEntity)
	expect(t, w.c.do("PUT", "/api/v1/settings/tmdb", map[string]string{"apiKey": tmdbKey}, &st), http.StatusOK)
	if st["configured"] != true || st["last4"] != "cdef" {
		t.Fatalf("tmdb status = %v", st)
	}
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{
		"name": "Lighthouse", "kind": "torznab", "url": w.torznab.URL, "apiKey": "ixkey-torznab", "priority": 25,
		"enabled": true, "enableRss": true, "enableSearch": true, "categories": []int{2000},
	}, nil), http.StatusCreated)
	u, _ := url.Parse(w.qbit.URL)
	port, _ := strconv.Atoi(u.Port())
	expect(t, w.c.do("POST", "/api/v1/clients", map[string]any{
		"kind": "qbittorrent", "name": "qBittorrent", "host": u.Hostname(), "port": port, "username": "admin",
		"secret": "wrong", "enabled": true, "removeCompleted": false,
	}, nil), http.StatusUnprocessableEntity)
	expect(t, w.c.do("POST", "/api/v1/clients", map[string]any{
		"kind": "qbittorrent", "name": "qBittorrent", "host": u.Hostname(), "port": port, "username": "admin",
		"secret": "qbit-secret-pass", "category": "stayarr-films", "enabled": true, "removeCompleted": false,
	}, nil), http.StatusCreated)

	var profiles []map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles", nil, &profiles), http.StatusOK)
	for _, p := range profiles {
		w.profiles[p["name"].(string)] = int64(p["id"].(float64))
	}
	return w
}

type sseEvent struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// events opens the SSE stream and returns a channel of events.
// sseDropped counts events a test's reader dropped because it fell behind.
var sseDropped atomic.Int64

func (w *filmWorld) events(t *testing.T) <-chan sseEvent {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", w.h.srv.URL+"/api/v1/events", nil)
	resp, err := w.c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan sseEvent, 256)
	go func() {
		defer resp.Body.Close()
		defer close(ch)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			data, ok := strings.CutPrefix(sc.Text(), "data: ")
			if !ok {
				continue
			}
			var ev sseEvent
			if json.Unmarshal([]byte(data), &ev) == nil {
				select {
				case ch <- ev:
				default:
					sseDropped.Add(1) // the test fell behind; say so if it matters
				}
			}
		}
	}()
	return ch
}

func waitFor(t *testing.T, what string, timeout time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s\n%s\n%s", what, filterLogs(logsOf(t)), appStacks())
}

// TestFilmEndToEnd is the phase 2 checklist scenario: add Northlight with
// the 2160p profile → search → the best release is grabbed → progress
// streams to Activity → import hardlinks into the template path → history.
func TestFilmEndToEnd(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases, nil)
	events := w.events(t)

	// Lookup by title and by TMDB id.
	var look []map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/lookup?term=Northlight%202024", nil, &look), http.StatusOK)
	if len(look) != 1 || look[0]["tmdbId"].(float64) != 812001 {
		t.Fatalf("lookup = %v", look)
	}
	expect(t, w.c.do("GET", "/api/v1/films/lookup?term=tmdb:812001", nil, &look), http.StatusOK)
	expect(t, w.c.do("GET", "/api/v1/films/lookup?term=tt9120010", nil, &look), http.StatusOK)
	if len(look) != 1 || look[0]["title"] != "Northlight" {
		t.Fatalf("imdb lookup = %v", look)
	}

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{
		"tmdbId": 812001, "profileId": w.profiles["Best Quality"], "monitored": true, "search": true,
	}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	if film["path"] != filepath.ToSlash(filepath.Join(w.media, "films", "Northlight (2024)")) {
		t.Fatalf("film path = %v", film["path"])
	}
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "monitored": true, "search": false}, nil), http.StatusConflict)

	// Watch the stream: grabbed → progress → import.done.
	var grabbed map[string]any
	var progress []float64
	imported := false
	timeout := time.After(20 * time.Second)
	for !imported {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("event stream closed")
			}
			switch ev.Type {
			case "release.grabbed":
				_ = json.Unmarshal(ev.Data, &grabbed)
			case "download.progress":
				var p struct {
					Items []struct {
						ItemID   int64   `json:"itemId"`
						Progress float64 `json:"progress"`
					} `json:"items"`
				}
				_ = json.Unmarshal(ev.Data, &p)
				for _, it := range p.Items {
					if it.ItemID == id {
						progress = append(progress, it.Progress)
					}
				}
			case "import.done":
				imported = true
			}
		case <-timeout:
			t.Fatalf("no import: grabbed=%v progress=%v\nlogs:\n%s", grabbed, progress, w.h.logs.String())
		}
	}
	if grabbed["title"] != "Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR" || grabbed["quality"] != "Remux-2160p" {
		t.Fatalf("grabbed %v", grabbed)
	}
	if len(progress) < 2 || progress[0] >= 1 {
		t.Fatalf("progress over SSE = %v", progress)
	}
	if got := w.qbit.Added(); len(got) != 1 {
		t.Fatalf("qBittorrent got %v", got)
	}

	// The file is hardlinked into the template path.
	dest := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Remux-2160p].mkv")
	src := filepath.Join(w.downloads, grabbed["title"].(string), grabbed["title"].(string)+".mkv")
	di, err := os.Stat(dest)
	if err != nil {
		t.Fatalf("imported file: %v", err)
	}
	si, err := os.Stat(src)
	if err != nil {
		t.Fatalf("download still seeding: %v", err)
	}
	if !os.SameFile(di, si) {
		t.Fatal("import should hardlink (same file), not copy")
	}

	// The film shows the file; history has grabbed then imported.
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(float64(id)), nil, &film), http.StatusOK)
	if film["state"] != "ondisk" || film["file"].(map[string]any)["quality"] != "Remux-2160p" || film["cutoffMet"] != true {
		t.Fatalf("film after import = %v", film)
	}
	var hist []map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(float64(id))+"/history", nil, &hist), http.StatusOK)
	if len(hist) != 2 || hist[0]["event"] != "imported" || hist[1]["event"] != "grabbed" {
		t.Fatalf("history = %v", hist)
	}
	if hist[0]["data"].(map[string]any)["method"] != "hardlink" {
		t.Fatalf("import method = %v", hist[0]["data"])
	}
	var q map[string]any
	expect(t, w.c.do("GET", "/api/v1/queue", nil, &q), http.StatusOK)
	if len(q["items"].([]any)) != 0 || len(q["recent"].([]any)) != 1 {
		t.Fatalf("queue = %v", q)
	}

	// Nothing leaked the indexer key, the client password or the TMDB key.
	for _, secret := range []string{"ixkey-torznab", "qbit-secret-pass", tmdbKey} {
		if strings.Contains(w.h.logs.String(), secret) {
			t.Fatalf("logs contain a secret %q", secret[:4])
		}
	}

	// The Films grid lists it as on disk.
	var page map[string]any
	expect(t, w.c.do("GET", "/api/v1/films?state=ondisk", nil, &page), http.StatusOK)
	if page["total"].(float64) != 1 {
		t.Fatalf("page = %v", page)
	}
}

// TestManualSearch checks every candidate is shown with indexer, size,
// age, peers, quality, score and plain-English reasons.
func TestManualSearch(t *testing.T) {
	t.Parallel()
	rels := append([]testfakes.Release{}, northlightReleases...)
	rels = append(rels, testfakes.Release{Title: "Southlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 18 << 30, Age: time.Hour, Seeders: 5})
	w := newFilmWorld(t, rels, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Best Quality"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))

	var res struct {
		Decisions []struct {
			Candidate struct {
				Title, Indexer, Protocol, DownloadURL string
				Size                                  int64
				Seeders                               int
				PublishDate                           time.Time
			}
			Quality     struct{ Name string }
			Score       int
			Recommended bool
			Rejections  []struct {
				Code, Message string
				Permanent     bool
			}
		}
		Indexers []struct {
			Indexer string
			Count   int
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions) != len(rels) {
		t.Fatalf("want every candidate (%d), got %d", len(rels), len(res.Decisions))
	}
	best := res.Decisions[0]
	if !best.Recommended || best.Quality.Name != "Remux-2160p" || len(best.Rejections) != 0 {
		t.Fatalf("recommended = %+v", best)
	}
	reasons := map[string]string{}
	for _, d := range res.Decisions {
		c := d.Candidate
		if c.Indexer != "Lighthouse" || c.Size == 0 || c.PublishDate.IsZero() || c.Protocol != "torrent" || c.DownloadURL != "" {
			t.Fatalf("candidate missing details: %+v", c)
		}
		for _, r := range d.Rejections {
			reasons[c.Title] += r.Message + ";"
		}
	}
	want := map[string]string{
		"Northlight.2024.1080p.BluRay.x264-SPARKS":            "Bluray-1080p isn't allowed in profile Best Quality",
		"Northlight.2024.German.2160p.UHD.BluRay.x265-WeTeam": "Wrong language: German, profile wants English",
		"Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-NOSEED":    "Only 0 seeders; profile Best Quality needs at least 20",
		"Southlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX":      `Couldn't match "Southlight" (2024) to Northlight (2024)`,
	}
	for title, msg := range want {
		if !strings.Contains(reasons[title], msg) {
			t.Errorf("%s: reasons %q, want %q", title, reasons[title], msg)
		}
	}

	// Grab a specific (non-recommended) release by hand.
	var item map[string]any
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/1"}, &item), http.StatusCreated)
	if item["title"] != "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX" || item["quality"] != "WEBDL-2160p" {
		t.Fatalf("manual grab = %v", item)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": "nope"}, nil), http.StatusConflict)
	// Pause and resume it in the client.
	qid := jsonNum(item["id"].(float64))
	expect(t, w.c.do("POST", "/api/v1/queue/"+qid+"/pause", map[string]any{"paused": true}, nil), http.StatusAccepted)
	var q struct {
		Items []struct {
			ID     int64
			Status string
		}
	}
	waitFor(t, "the download to pause", 10*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "paused"
	})
	// Phase 9: Resume all (Activity's queue header) resumes it.
	var all struct {
		Changed int
		Failed  []string
	}
	expect(t, w.c.do("POST", "/api/v1/queue/pause-all", map[string]any{"paused": false}, &all), http.StatusOK)
	if all.Changed != 1 || len(all.Failed) != 0 {
		t.Fatalf("resume all = %+v", all)
	}
	waitFor(t, "the download to resume and import", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 0
	})
}

// TestSampleOnlyBlocks checks a sample-only download is blocked with
// choices, and "block and search" blocklists it and searches again.
func TestSampleOnlyBlocks(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{{
		Title: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 18 << 30, Age: 48 * time.Hour, Seeders: 60, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: "Sample/northlight.sample.mkv", Size: 512 << 10}, {Path: "readme.nfo", Size: 100}},
	}}
	w := newFilmWorld(t, rels, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["UHD-2160p"], "monitored": true, "search": true}, &film), http.StatusCreated)

	var q struct {
		Items []struct {
			ID      int64
			Status  string
			Blocked *struct {
				Code, Title, Detail string
				Choices             []struct{ Action, Label string }
			}
		}
	}
	waitFor(t, "a blocked import", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "blocked"
	})
	b := q.Items[0].Blocked
	if b == nil || b.Code != "sample_only" || !strings.Contains(b.Detail, "northlight.sample.mkv") {
		t.Fatalf("blocked = %+v", b)
	}
	actions := []string{}
	for _, c := range b.Choices {
		actions = append(actions, c.Action+"="+c.Label)
	}
	if strings.Join(actions, ",") != "blocklist_search=Block and search again,inspect=Inspect files,remove=Remove download" {
		t.Fatalf("choices = %v", actions)
	}
	var files []map[string]any
	expect(t, w.c.do("GET", "/api/v1/queue/"+jsonNum(float64(q.Items[0].ID))+"/files", nil, &files), http.StatusOK)
	if len(files) != 2 || !strings.HasSuffix(files[0]["name"].(string), "northlight.sample.mkv") {
		t.Fatalf("files = %v", files)
	}
	expect(t, w.c.do("POST", "/api/v1/queue/"+jsonNum(float64(q.Items[0].ID))+"/resolve", map[string]string{"action": "blocklist_search"}, nil), http.StatusAccepted)
	var bl []map[string]any
	expect(t, w.c.do("GET", "/api/v1/blocklist", nil, &bl), http.StatusOK)
	if len(bl) != 1 || bl[0]["sourceTitle"] != rels[0].Title {
		t.Fatalf("blocklist = %v", bl)
	}
	// The re-search finds only the blocklisted release, so nothing new is grabbed.
	waitFor(t, "the search to finish", 10*time.Second, func() bool {
		var jobs []map[string]any
		w.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &jobs)
		for _, j := range jobs {
			if j["kind"] == "film_search" && j["status"] == "done" && strings.Contains(j["message"].(string), "0 acceptable") {
				return true
			}
		}
		return false
	})
	if got := w.qbit.Added(); len(got) != 1 {
		t.Fatalf("blocklisted release grabbed again: %v", got)
	}
}

// TestCrossDeviceImportAndRecycle: when hardlinking fails across devices the
// importer copies and verifies; an upgrade sends the old file to the
// recycle bin rather than overwriting it.
func TestCrossDeviceImportAndRecycle(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases[:2], func(o *app.Options) {
		o.Link = func(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EXDEV} }
	})
	// Raise the Any profile's cutoff to Remux-2160p so 2160p is an upgrade.
	var prof map[string]any
	pid := jsonNum(float64(w.profiles["Any"]))
	expect(t, w.c.do("GET", "/api/v1/profiles/"+pid, nil, &prof), http.StatusOK)
	prof["cutoff"] = 31
	expect(t, w.c.do("PUT", "/api/v1/profiles/"+pid, prof, nil), http.StatusOK)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))

	// Grab the 1080p by hand, then the 2160p as an upgrade.
	var res map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, nil), http.StatusCreated)
	first := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	waitFor(t, "the first import", 15*time.Second, func() bool { _, err := os.Stat(first); return err == nil })

	var hist []map[string]any
	waitFor(t, "history", 5*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id+"/history", nil, &hist)
		return len(hist) == 2
	})
	data := hist[0]["data"].(map[string]any)
	if data["method"] != "copy" {
		t.Fatalf("cross-device import should copy, got %v", data["method"])
	}
	src := filepath.Join(w.downloads, "Northlight.2024.1080p.BluRay.x264-SPARKS", "Northlight.2024.1080p.BluRay.x264-SPARKS.mkv")
	si, _ := os.Stat(src)
	di, _ := os.Stat(first)
	if os.SameFile(si, di) || si.Size() != di.Size() {
		t.Fatal("copy should be a separate file of the same size")
	}

	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/1"}, nil), http.StatusCreated)
	second := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [WEBDL-2160p].mkv")
	waitFor(t, "the upgrade", 15*time.Second, func() bool { _, err := os.Stat(second); return err == nil })
	if _, err := os.Stat(first); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the replaced file should have left the library folder")
	}
	recycled := filepath.Join(w.media, ".recycle", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	if st, err := os.Stat(recycled); err != nil || st.Size() != si.Size() {
		t.Fatalf("old file not in the recycle bin: %v", err)
	}
	waitFor(t, "upgrade history", 5*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id+"/history", nil, &hist)
		return len(hist) == 4 && hist[0]["event"] == "upgraded"
	})
}

// testLogs holds each test's own app log, by test name. A failed wait
// used to print the log of whichever app had been started last: with tests
// waiting their turn after t.Parallel, that was another test's (v0.2.3: a
// stress failure in TestImportLinksFilesInPlace came with
// TestTrackListArrivesAfterGrab's log). Worlds are built side by side now
// (t.Parallel comes first), so there is no "last app" to fall back on.
var testLogs sync.Map

// logsOf returns the log of t's own app (its top-level test's, for a
// subtest), or nil when t never started one.
func logsOf(t *testing.T) *syncBuffer {
	name, _, _ := strings.Cut(t.Name(), "/")
	if l, ok := testLogs.Load(name); ok {
		return l.(*syncBuffer)
	}
	return nil
}

func filterLogs(b *syncBuffer) string {
	if b == nil {
		return ""
	}
	var out []string
	for _, l := range strings.Split(b.String(), "\n") {
		if !strings.Contains(l, `"level":"DEBUG"`) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// TestUsenetRSSAndMove: RSS sync finds a wanted film on a Newznab indexer,
// sends it to SABnzbd, and the finished download is moved into place.
func TestUsenetRSSAndMove(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	nzb := testfakes.NewIndexer(false, "ixkey-newznab", []testfakes.Release{
		{Title: "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", Size: 11 << 30, Age: 5 * time.Hour, Grabs: 300},
		{Title: "Some.Other.Film.2019.1080p.BluRay.x264-NOGRP", Size: 9 << 30, Age: 2 * time.Hour},
	})
	t.Cleanup(nzb.Close)
	sab := testfakes.NewSAB("sab-api-key-1234", filepath.Join(w.downloads, "complete"))
	t.Cleanup(sab.Close)
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{
		"name": "Harbour", "kind": "newznab", "url": nzb.URL, "apiKey": "ixkey-newznab", "priority": 10,
		"enabled": true, "enableRss": true, "enableSearch": false,
	}, nil), http.StatusCreated)
	u, _ := url.Parse(sab.URL)
	port, _ := strconv.Atoi(u.Port())
	expect(t, w.c.do("POST", "/api/v1/clients", map[string]any{
		"kind": "sabnzbd", "name": "SABnzbd", "host": u.Hostname(), "port": port, "secret": "sab-api-key-1234",
		"category": "stayarr-films", "enabled": true, "removeCompleted": true,
	}, nil), http.StatusCreated)

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812002, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": false}, &film), http.StatusCreated)
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/system/schedules/rss_sync/run", nil, &job), http.StatusAccepted)
	dest := filepath.Join(w.media, "films", "Glass Harbour (2025)", "Glass Harbour (2025) [Bluray-1080p].mkv")
	waitFor(t, "the usenet import", 15*time.Second, func() bool { _, err := os.Stat(dest); return err == nil })
	src := filepath.Join(w.downloads, "complete", "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", "Glass.Harbour.2025.1080p.BluRay.x264-FLUX.mkv")
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a usenet import should move the file, leaving nothing behind")
	}
	var hist []map[string]any
	waitFor(t, "history", 5*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+jsonNum(film["id"].(float64))+"/history", nil, &hist)
		return len(hist) == 2
	})
	if hist[0]["data"].(map[string]any)["method"] != "move" {
		t.Fatalf("method = %v", hist[0]["data"])
	}
	expect(t, w.c.do("GET", "/api/v1/system/jobs/"+jsonNum(job["id"].(float64)), nil, &job), http.StatusOK)
	if !strings.Contains(job["message"].(string), "1 grabbed") {
		t.Fatalf("rss job = %v", job["message"])
	}
}

// TestPreviewMatchesSearch: the Profiles score band and a real search use
// the same code path, so they score every release name the same way.
func TestPreviewMatchesSearch(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, northlightReleases, nil)
	trash := `[
	 {"trash_id":"hdr","name":"HDR","includeCustomFormatWhenRenaming":false,"specifications":[{"name":"HDR","implementation":"ReleaseTitleSpecification","negate":false,"required":true,"fields":{"value":"\\bHDR(\\b|\\d)"}}]},
	 {"trash_id":"atmos","name":"TrueHD ATMOS","includeCustomFormatWhenRenaming":false,"specifications":[{"name":"TrueHD","implementation":"ReleaseTitleSpecification","negate":false,"required":true,"fields":{"value":"\\bTrue[ .-]?HD\\b"}},{"name":"ATMOS","implementation":"ReleaseTitleSpecification","negate":false,"required":true,"fields":{"value":"\\bATMOS(\\b|\\d)"}}]},
	 {"trash_id":"remux","name":"Remux Tier 01","includeCustomFormatWhenRenaming":false,"specifications":[{"name":"Remux","implementation":"QualityModifierSpecification","negate":false,"required":true,"fields":{"value":5}},{"name":"FraMeSToR","implementation":"ReleaseGroupSpecification","negate":false,"required":false,"fields":{"value":"^(FraMeSToR)$"}}]},
	 {"trash_id":"web","name":"WEB Tier 01","includeCustomFormatWhenRenaming":false,"specifications":[{"name":"FLUX","implementation":"ReleaseGroupSpecification","negate":false,"required":false,"fields":{"value":"^(FLUX|NTb)$"}}]},
	 {"trash_id":"lq","name":"LQ","includeCustomFormatWhenRenaming":false,"specifications":[{"name":"NOSEED","implementation":"ReleaseGroupSpecification","negate":false,"required":false,"fields":{"value":"^NOSEED$"}}]}
	]`
	var formats []map[string]any
	expect(t, w.c.do("POST", "/api/v1/custom-formats/import", json.RawMessage(trash), &formats), http.StatusOK)
	if len(formats) != 5 {
		t.Fatalf("imported %d formats", len(formats))
	}
	pid := jsonNum(float64(w.profiles["UHD-2160p"]))
	var prof map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles/"+pid, nil, &prof), http.StatusOK)
	scores := map[string]any{}
	for i, f := range formats {
		scores[jsonNum(f["id"].(float64))] = []int{50, 30, 100, 60, -1000}[i]
	}
	prof["formatScores"] = scores
	expect(t, w.c.do("PUT", "/api/v1/profiles/"+pid, prof, nil), http.StatusOK)

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["UHD-2160p"], "monitored": true, "search": false}, &film), http.StatusCreated)
	var res struct {
		Decisions []struct {
			Candidate struct{ Title string }
			Score     int
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(film["id"].(float64))+"/releases", nil, &res), http.StatusOK)
	nonZero := 0
	for _, d := range res.Decisions {
		var pv struct{ Score int }
		expect(t, w.c.do("POST", "/api/v1/profiles/"+pid+"/preview", map[string]string{"title": d.Candidate.Title}, &pv), http.StatusOK)
		if pv.Score != d.Score {
			t.Errorf("%s: preview %d, search %d", d.Candidate.Title, pv.Score, d.Score)
		}
		if d.Score != 0 {
			nonZero++
		}
	}
	if nonZero < 3 {
		t.Fatalf("formats should have scored several releases; got %d non-zero", nonZero)
	}
	// The unsaved-profile preview agrees too.
	var pv struct{ Score int }
	expect(t, w.c.do("POST", "/api/v1/profiles/preview", map[string]any{"title": northlightReleases[2].Title, "profile": prof}, &pv), http.StatusOK)
	if pv.Score != 180 {
		t.Fatalf("unsaved preview score = %d, want 180 (HDR 50 + TrueHD ATMOS 30 + Remux Tier 01 100)", pv.Score)
	}
}

// Field notes item 117: a search whose results were mostly other titles
// said only `Couldn't match "The School Nurse Files 2020"`, though the
// right film was there, turned down for quality. The line leads with the
// right title's reason now, with the counts.
func TestASearchSaysWhyTheRightTitleWasTurnedDown(t *testing.T) {
	t.Parallel()
	rels := []testfakes.Release{
		{Title: "The.School.Nurse.Files.2020.2160p.NF.WEB-DL.DDP5.1.HDR.H.265-FLUX", Size: 14 << 30, Age: 48 * time.Hour, Seeders: 60},
		{Title: "Halcyon.Road.2021.2160p.WEB-DL.DDP5.1.H.265-FLUX", Size: 16 << 30, Age: 48 * time.Hour, Seeders: 60},
		{Title: "Northlight.2024.1080p.BluRay.x264-SPARKS", Size: 12 << 30, Age: 48 * time.Hour, Seeders: 60, TMDbID: 812001},
	}
	w := newFilmWorld(t, rels, nil)
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["UHD-2160p"], "monitored": true, "search": true}, nil),
		http.StatusCreated)
	var msg string
	waitFor(t, "the search to finish", 10*time.Second, func() bool {
		var jobs []map[string]any
		w.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &jobs)
		for _, j := range jobs {
			if j["kind"] == "film_search" && j["status"] == "done" {
				msg, _ = j["message"].(string)
				return true
			}
		}
		return false
	})
	want := "Northlight · 3 found · 0 acceptable · Bluray-1080p isn't allowed in profile UHD-2160p · 1 turned down for quality, 2 for another title"
	if msg != want {
		t.Fatalf("the search's line:\n got %q\nwant %q", msg, want)
	}
}
