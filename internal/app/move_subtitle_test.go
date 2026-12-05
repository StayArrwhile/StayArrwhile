package app_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/bulk"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestFilesWrittenDuringACopyMoveWithTheTitle is item 156 M-2, over its
// class (rule 8): every file that lands in a title's folder while it is
// copied to another disk. A subtitle placed during the copy stayed in the
// old folder, its row pointed at the new one where there was no file, and
// the owner was told to delete the real one. Now a subtitle is written
// only in the title's turn, which the move holds, so it waits for the next
// run and lands in the new folder; and anything else that appears or
// changes in the old folder during the copy (by size or by time) is copied
// too, so nothing is left behind.
func TestFilesWrittenDuringACopyMoveWithTheTitle(t *testing.T) {
	copying := make(chan struct{}, 1)
	release := make(chan struct{})
	disk := bulk.Disk{
		Rename: func(from, to string) error {
			if !strings.HasPrefix(filepath.Base(from), ".stayarrwhile-moving-") {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
			}
			return os.Rename(from, to)
		},
		CopyFile: func(ctx context.Context, from, to string, wrote func(int64)) error {
			if strings.HasSuffix(from, ".mkv") {
				select {
				case copying <- struct{}{}:
					<-release
				default:
				}
			}
			return bulk.CopyFile(ctx, from, to, wrote)
		},
		SameDisk:  func(string, string) bool { return false },
		FreeSpace: func(string) (int64, error) { return 2 << 40, nil },
	}
	subs := []testfakes.OSSub{{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3, Count: 120,
		Content: testfakes.FakeSRT("Salt in the Wiring", 0)}}
	releases := []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}}
	w := &subWorld{prober: &fakeProber{tracks: map[string][]subtitles.Track{}}, syncer: &fakeSyncer{shift: -420 * time.Millisecond}}
	w.os = testfakes.NewOpenSubtitles("fake-os-key", map[string]string{"harbourh": "os-pass"}, subs, "127.0.0.1:0")
	t.Cleanup(w.os.Close)
	w.seriesWorld = newSeriesWorldWith(t, releases, func(o *app.Options) {
		o.OpenSubtitlesURL, o.SubtitleProber, o.SubtitleSyncer, o.MoveDisk = w.os.BaseURL(), w.prober, w.syncer, disk
		o.SubtitleTurnWait = 300 * time.Millisecond
	})
	w.os.Now = w.clock.Now
	// Registered after the world, so it runs first: a failure lets the
	// copy go rather than leave the app's shutdown waiting on it.
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	t.Cleanup(free)
	expect(t, w.c.do("PUT", "/api/v1/subtitles/providers/opensubtitles", map[string]any{"enabled": true, "username": "harbourh",
		"apiKey": "fake-os-key", "password": "os-pass"}, nil), http.StatusOK)

	// The import's subtitle search waits in its sync while the move starts.
	w.syncer.gate = make(chan struct{})
	id, video := w.importEpisode(t, "S02E03", "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv")
	oldDir := filepath.Dir(filepath.Dir(video))
	art := filepath.Join(oldDir, "folder.jpg")
	if err := os.WriteFile(art, []byte("artwork-v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the subtitle's sync", 10*time.Second, func() bool {
		var act map[string]any
		w.c.do("GET", "/api/v1/subtitles/activity", nil, &act)
		a, _ := act["active"].([]any)
		return len(a) > 0
	})
	tv2 := filepath.Join(w.media, "tv2")
	var rf map[string]any
	expect(t, w.c.do("POST", "/api/v1/root-folders", map[string]any{"kind": "tv", "path": tv2, "createMissing": true}, &rf), http.StatusCreated)
	var out bulkResult
	expect(t, w.c.do("POST", "/api/v1/series/bulk", map[string]any{"ids": []int64{int64(id)},
		"change": map[string]any{"action": "rootFolder", "rootFolderId": rf["id"]}}, &out), http.StatusOK)
	<-copying // folder.jpg is copied before the video (alphabetically), Season 02 after

	// During the copy: the subtitle's sync ends (its write waits for the
	// title's turn, then is left for the next run), a file appears, and a
	// copied one changes without changing its size.
	close(w.syncer.gate)
	waitFor(t, "the subtitle search to end", 10*time.Second, func() bool {
		var act map[string]any
		w.c.do("GET", "/api/v1/subtitles/activity", nil, &act)
		a, _ := act["active"].([]any)
		return len(a) == 0
	})
	srt := strings.TrimSuffix(video, ".mkv") + ".en.srt"
	if exists(srt) {
		t.Fatalf("a subtitle was written into the folder being copied: %s", srt)
	}
	if err := os.WriteFile(filepath.Join(oldDir, "notes.nfo"), []byte("<tvshow/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(art, []byte("artwork-v2"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(art, later, later); err != nil {
		t.Fatal(err)
	}
	free()
	job := waitJob(t, w.c, map[string]any{"id": float64(out.JobID)})
	if msg, _ := job["message"].(string); job["status"] != "done" || strings.Contains(msg, "stayed in") {
		t.Fatalf("the move: %v", job)
	}
	newDir := filepath.Join(tv2, filepath.Base(oldDir))
	if exists(oldDir) {
		t.Errorf("the old folder is still there: %s", oldDir)
	}
	if b, err := os.ReadFile(filepath.Join(newDir, "folder.jpg")); err != nil || string(b) != "artwork-v2" {
		t.Errorf("folder.jpg changed during the copy, the new folder has %q (%v)", b, err)
	}
	if !exists(filepath.Join(newDir, "notes.nfo")) {
		t.Errorf("a file that appeared during the copy wasn't moved")
	}

	// The next search places the subtitle in the new folder.
	expect(t, w.c.do("POST", "/api/v1/subtitles/items/series/"+jsonNum(id)+"/search", nil, nil), http.StatusAccepted)
	newSrt := filepath.Join(newDir, "Season 02", filepath.Base(srt))
	waitFor(t, "the subtitle in the new folder", 10*time.Second, func() bool { return exists(newSrt) })
	// A plain string: the package keeps off database/sql's types, which
	// the linter's sqlclosecheck takes as its cue to check every query here.
	var subPath string
	waitFor(t, "the subtitle recorded", 10*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT COALESCE(MAX(path), '') FROM subtitle_files WHERE source = 'download'`).Scan(&subPath)
		return subPath != ""
	})
	if filepath.Clean(filepath.FromSlash(subPath)) != filepath.Clean(newSrt) {
		t.Errorf("the subtitle's row says %s, it's at %s", subPath, newSrt)
	}
}
