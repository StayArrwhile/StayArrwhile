package app_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestImportWaitsForTheMove is field notes item 12 (3): with "Keep
// incomplete torrents in", qBittorrent finishes a torrent in its incomplete
// folder and then moves it to the save path ("stalledUP", then "moving",
// with content_path still in the incomplete folder and progress 1). The
// import must wait for the move instead of blocking on a folder it can't
// see.
func TestImportWaitsForTheMove(t *testing.T) {
	w := newFilmWorld(t, northlightReleases[:1], nil)
	t.Parallel()
	incomplete := filepath.Join(t.TempDir(), "incomplete")
	w.qbit.Configure(func(q *testfakes.QBit) {
		q.DownloadDir = incomplete
		q.MovePolls = 6
		q.ReportPath = reportAs(incomplete, "/srv/qbittorrent/incomplete")
	})
	events := w.events(t)

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))

	sawNote := false
	handle := func(ev sseEvent) {
		switch ev.Type {
		case "import.blocked":
			t.Fatalf("the import blocked instead of waiting for the move: %s", ev.Data)
		case "download.progress":
			var p struct{ Items []struct{ Note string } }
			_ = json.Unmarshal(ev.Data, &p)
			for _, it := range p.Items {
				if strings.Contains(it.Note, "moving the finished files") {
					sawNote = true
				}
			}
		}
	}
	// Each pass takes every event waiting, not one: download.progress comes
	// every poll (40 ms), and under -race a pass with its GET is slower than
	// that, so taking one per pass let the buffer fill and the few "moving"
	// notes were dropped by the reader (CI flake in v0.2.1 and v0.2.2).
	drain := func() {
		for {
			select {
			case ev, ok := <-events:
				if !ok {
					return
				}
				handle(ev)
			default:
				return
			}
		}
	}
	deadline := time.After(20 * time.Second)
	for film["state"] != "ondisk" {
		drain()
		select {
		case <-deadline:
			t.Fatalf("film never imported: %v\n%s", film, filterLogs(w.h.logs))
		case <-time.After(50 * time.Millisecond):
		}
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
	}
	// The last events may still be on their way when the import lands.
	for end := time.Now().Add(500 * time.Millisecond); !sawNote && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		drain()
	}
	if !sawNote {
		t.Errorf("Activity never said the client was moving the files (test readers dropped %d events so far)", sseDropped.Load())
	}
	var hist []map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/history", nil, &hist), http.StatusOK)
	for _, h := range hist {
		if h["event"] == "blocked" {
			t.Fatalf("history has a block: %v", hist)
		}
	}
	// Imported from the save path, where the files ended up.
	src := filepath.Join(w.downloads, northlightReleases[0].Title, northlightReleases[0].Title+".mkv")
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("the fake didn't move the files to the save path: %v", err)
	}
}

// TestUpgradeKeepsTheOldFileUntilTheCopyIsDone is field notes item 12 (2, 4
// and 1): an upgrade copied across filesystems leaves the old file in the
// library until the new copy is complete; the copy is staged under a name
// without a leading dot (the NAS hides dot-files); and Activity hears the
// copy's progress.
func TestUpgradeKeepsTheOldFileUntilTheCopyIsDone(t *testing.T) {
	var mu sync.Mutex
	var oldAtCopy []bool
	var staged []string
	var first string
	w := newFilmWorld(t, northlightReleases[:2], func(o *app.Options) {
		o.Link = func(src, tmp string) error {
			mu.Lock()
			defer mu.Unlock()
			staged = append(staged, filepath.Base(tmp))
			if first != "" && strings.Contains(filepath.Base(src), "2160p") && strings.HasSuffix(src, ".mkv") {
				_, err := os.Stat(first)
				oldAtCopy = append(oldAtCopy, err == nil)
			}
			return &os.LinkError{Op: "link", Err: syscall.EXDEV} // copy, as across the network
		}
	})
	t.Parallel()
	upgradeToRemux(t, w)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	events := w.events(t)

	grab(t, w, id, 0)
	mu.Lock()
	first = filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	mu.Unlock()
	waitFor(t, "the first import", 15*time.Second, func() bool { _, err := os.Stat(first); return err == nil })

	grab(t, w, id, 1)
	second := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [WEBDL-2160p].mkv")
	waitFor(t, "the upgrade", 15*time.Second, func() bool { _, err := os.Stat(second); return err == nil })

	mu.Lock()
	defer mu.Unlock()
	if len(oldAtCopy) != 1 || !oldAtCopy[0] {
		t.Fatalf("the old file had left the library before the new copy started: %v", oldAtCopy)
	}
	for _, s := range staged {
		if strings.HasPrefix(s, ".") {
			t.Fatalf("staged file %q starts with a dot; NAS shares hide or refuse those", s)
		}
	}
	if _, err := os.Stat(first); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the replaced file should have left the library folder")
	}
	recycled := filepath.Join(w.media, ".recycle", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	if _, err := os.Stat(recycled); err != nil {
		t.Fatalf("old file not in the recycle bin: %v", err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(w.media, "films", "Northlight (2024)", "*stayarr*"))
	if len(leftovers) != 0 {
		t.Fatalf("staged files left behind: %v", leftovers)
	}

	// Activity heard the copy: bytes of a total, by copy.
	saw := false
	for !saw {
		select {
		case ev := <-events:
			if ev.Type != "download.progress" {
				continue
			}
			var p struct {
				Items []struct {
					Import *struct {
						Bytes, Total int64
						Method       string
					}
				}
			}
			_ = json.Unmarshal(ev.Data, &p)
			for _, it := range p.Items {
				if it.Import != nil && it.Import.Total > 0 {
					saw = true
				}
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no import progress reached Activity")
		}
	}
}

// TestFailedPlacementPutsTheOldFileBack: if the new file can't be renamed
// into place after the old one was moved aside, the old file comes back,
// so the library never loses the title.
func TestFailedPlacementPutsTheOldFileBack(t *testing.T) {
	w := newFilmWorld(t, northlightReleases[:2], func(o *app.Options) {
		o.Rename = func(from, to string) error {
			base := filepath.Base(from)
			if strings.Contains(to, "WEBDL-2160p") && (strings.HasPrefix(base, ".stayarr-import-") || strings.HasSuffix(base, ".partial")) {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EACCES}
			}
			return os.Rename(from, to)
		}
	})
	t.Parallel()
	upgradeToRemux(t, w)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)
	first := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	waitFor(t, "the first import", 15*time.Second, func() bool { _, err := os.Stat(first); return err == nil })

	grab(t, w, id, 1)
	var q queueView
	waitFor(t, "the upgrade to block", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "blocked"
	})
	if b := q.Items[0].Blocked; b == nil || b.Code != "transfer_failed" {
		t.Fatalf("blocked = %+v", b)
	}
	if _, err := os.Stat(first); err != nil {
		t.Fatalf("the old file should be back in the library: %v", err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(w.media, "films", "Northlight (2024)", "*stayarr*"))
	if len(leftovers) != 0 {
		t.Fatalf("staged files left behind: %v", leftovers)
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id, nil, &film), http.StatusOK)
	if f, _ := film["file"].(map[string]any); f == nil || f["quality"] != "Bluray-1080p" {
		t.Fatalf("film file = %v", film["file"])
	}
}

// upgradeToRemux raises the Any profile's cutoff to Remux-2160p, so a
// 2160p release upgrades a 1080p file.
func upgradeToRemux(t *testing.T, w *filmWorld) {
	t.Helper()
	var prof map[string]any
	pid := jsonNum(float64(w.profiles["Any"]))
	expect(t, w.c.do("GET", "/api/v1/profiles/"+pid, nil, &prof), http.StatusOK)
	prof["cutoff"] = 31
	expect(t, w.c.do("PUT", "/api/v1/profiles/"+pid, prof, nil), http.StatusOK)
}

// grab grabs the film's release n (the torznab fake's /details/n) by hand.
func grab(t *testing.T, w *filmWorld, id string, n int) {
	t.Helper()
	var res map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/" + jsonNum(float64(n))}, nil), http.StatusCreated)
}

// TestShutdownMidImportRecordsTheFile is audit R3-2 (field notes item 127):
// Shutdown or Restart cancels every job while an upgrade is placing its
// file. Placing doesn't stop (it can't be undone halfway), so the old file
// was recycled and the new one put in place, and then the database write
// failed on the cancelled context: the film still pointed at the recycled
// file, and the new one sat in its folder unrecorded. Now an import that
// has started placing files runs to the end and records them.
func TestShutdownMidImportRecordsTheFile(t *testing.T) {
	staging, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w := newFilmWorld(t, northlightReleases[:2], func(o *app.Options) {
		o.Link = func(src, tmp string) error {
			if strings.Contains(filepath.Base(src), "2160p") && strings.HasSuffix(src, ".mkv") {
				once.Do(func() { close(staging) })
				select {
				case <-release:
				case <-time.After(20 * time.Second):
				}
			}
			return os.Link(src, tmp)
		}
	})
	upgradeToRemux(t, w)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)
	waitFor(t, "the 1080p file", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["file"] != nil
	})
	grab(t, w, id, 1)
	select {
	case <-staging:
	case <-time.After(15 * time.Second):
		t.Fatal("the 2160p import never started placing its file")
	}
	// Shutdown: the work context is cancelled while the file is being
	// placed, then the app waits for its work.
	w.h.stop()
	close(release)
	w.h.app.WaitWork()

	var path, status, errText string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT mf.path FROM films f JOIN media_files mf ON mf.id = f.file_id`).Scan(&path); err != nil {
		t.Fatalf("the film has no file record: %v", err)
	}
	if _, err := os.Stat(filepath.FromSlash(path)); err != nil {
		t.Fatalf("the film points at %s, which isn't there (recycled): %v", path, err)
	}
	if !strings.Contains(path, "2160p") {
		t.Fatalf("the film points at %s, not the 2160p file that was placed", path)
	}
	_ = w.h.app.DB.SQL.QueryRow(`SELECT status, error FROM downloads WHERE title LIKE '%2160p%'`).Scan(&status, &errText)
	if status != "imported" {
		t.Fatalf("the 2160p download is %s (%s), not imported", status, errText)
	}
}

// TestTwoImportsForOneFilmTakeTurns is audit R2-7 (field notes item 126):
// two downloads for one film (a better release let through while one was
// queued, or two grabbed by hand) finish together and the import pool
// imports both at once. Each read "no file yet" before the other
// committed, so neither replaced the other: the last commit won whatever
// its quality and the other file stayed in the folder, unlinked. Imports
// for one title now take turns, so the second sees the first's file and
// either upgrades it or is turned down.
func TestTwoImportsForOneFilmTakeTurns(t *testing.T) {
	webdl, bluray := "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb", "Northlight.2024.1080p.BluRay.x264-SPARKS"
	var arrived atomic.Int32
	both := make(chan struct{})
	var once sync.Once
	w := newFilmWorld(t, []testfakes.Release{
		{Title: webdl, Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: bluray, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
	}, func(o *app.Options) {
		o.Link = func(src, tmp string) error {
			// Wait (briefly) for the other import to reach this step too:
			// before the fix both got here at once.
			if arrived.Add(1) == 2 {
				once.Do(func() { close(both) })
			}
			select {
			case <-both:
			case <-time.After(2 * time.Second):
			}
			return os.Link(src, tmp)
		}
	})
	t.Parallel()
	w.qbit.Stick(webdl, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1000})
	w.qbit.Stick(bluray, testfakes.Stuck{State: "downloading", Seeds: 12, Speed: 1000})
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	fid := int64(film["id"].(float64))
	grab(t, w, id, 0)
	grab(t, w, id, 1)
	var n int
	waitFor(t, "both grabs", 10*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow("SELECT COUNT(*) FROM downloads WHERE item_kind = 'film'").Scan(&n)
		return n == 2
	})
	w.qbit.Unstick(webdl)
	w.qbit.Unstick(bluray)
	waitFor(t, "both imports to end", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow("SELECT COUNT(*) FROM downloads WHERE item_kind = 'film' AND status IN ('imported', 'blocked', 'failed')").Scan(&n)
		return n == 2
	})
	var files int
	_ = w.h.app.DB.SQL.QueryRow("SELECT COUNT(*) FROM media_files WHERE kind = 'film' AND item_id = ?", fid).Scan(&files)
	vids, _ := filepath.Glob(filepath.Join(filepath.FromSlash(film["path"].(string)), "*.mkv"))
	var linked string
	_ = w.h.app.DB.SQL.QueryRow("SELECT mf.path FROM films f JOIN media_files mf ON mf.id = f.file_id WHERE f.id = ?", fid).Scan(&linked)
	if files != 1 || len(vids) != 1 || linked == "" {
		t.Fatalf("two imports for one film both placed a file: %d records, files in the folder %v, linked %q", files, vids, linked)
	}
}
