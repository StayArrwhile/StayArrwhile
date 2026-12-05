package app_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/filefacts"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo/fakeprobe"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The file facts (v0.3.2). Every test here uses the fake ffprobe
// (internal/mediainfo/fakeprobe, answering with testdata/ffprobe) on files
// made in a temp dir; none runs a real ffprobe or reads real media.

type factsStatus struct {
	State        string
	Paused       bool
	Total        int64
	Read         int64
	Failed       int64
	Pace         string
	PerMinute    int
	Message      string
	JobID        int64 `json:"jobId"`
	Ffprobe      string
	FfprobeError string
}

// factsWorld is a booted app on the fake clock with a library of video
// files that StayArrwhile has never read: rows in media_files, files in a
// temp media folder.
type factsWorld struct {
	dir, media string
	fake       *clock.Fake
	prober     *fakeprobe.Prober
	h          *harness
	c          *client
	key        string
	ids        map[string]int64 // file name → media file id
	paths      map[string]string
}

func newFactsWorld(t *testing.T, names ...string) *factsWorld {
	t.Helper()
	dir := t.TempDir()
	w := &factsWorld{dir: dir, media: filepath.Join(dir, "media"), fake: clock.NewFake(time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)),
		prober: &fakeprobe.Prober{}, ids: map[string]int64{}, paths: map[string]string{}}
	w.boot(t)
	createOwner(t, w.c)
	// The API key from here on: these tests move the clock by months, past
	// any session.
	w.key = apiKey(t, w.c)
	w.c.key = w.key
	for _, n := range names {
		w.add(t, n, true)
	}
	return w
}

func (w *factsWorld) boot(t *testing.T) {
	t.Helper()
	w.h = bootWith(t, w.dir, func(o *app.Options) {
		o.Clock = w.fake
		o.SubtitleProber = w.prober
		o.FileFactsPoll = time.Millisecond
	})
	w.c = w.h.client()
	w.c.key = w.key
	// The start-up health checks write the recycle bin (media/_recycle) when
	// it isn't there: a test that compares the media folder before and after
	// its steps waits for them, or it races them.
	waitFor(t, "the start-up health checks", 20*time.Second, func() bool {
		var status string
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status FROM jobs WHERE kind = 'health_checks' ORDER BY id DESC LIMIT 1`).Scan(&status)
		return status == "done" || status == "failed"
	})
}

// restart stops the app as a shutdown does and starts it again on the same
// folder, clock and ffprobe.
func (w *factsWorld) restart(t *testing.T) {
	t.Helper()
	w.h.shutdown()
	w.boot(t)
}

// add records a library file, and writes it to disk unless onDisk is false.
func (w *factsWorld) add(t *testing.T, name string, onDisk bool) int64 {
	t.Helper()
	folder := filepath.Join(w.media, "films", strings.TrimSuffix(name, filepath.Ext(name)))
	path := filepath.Join(folder, name)
	body := []byte("not a real video: " + name)
	if onDisk {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mf, err := w.h.app.DB.Q.CreateMediaFile(context.Background(), dbgen.CreateMediaFileParams{Kind: "film", ItemID: int64(1000 + len(w.ids)),
		Path: filepath.ToSlash(path), Size: int64(len(body)), QualityID: 3, LanguagesJson: "[]", MediainfoJson: "{}", DateAdded: w.fake.Now().UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	w.ids[name], w.paths[name] = mf.ID, path
	return mf.ID
}

func (w *factsWorld) status(t *testing.T) factsStatus {
	t.Helper()
	var st factsStatus
	expect(t, w.c.do("GET", "/api/v1/system/file-facts", nil, &st), http.StatusOK)
	return st
}

// run starts "Read file details" as System's "Run now" does.
func (w *factsWorld) run(t *testing.T) int64 {
	t.Helper()
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/system/schedules/file_facts/run", nil, &job), http.StatusAccepted)
	return int64(job["id"].(float64))
}

// waitTried waits until n files have been read or found unreadable.
func (w *factsWorld) waitTried(t *testing.T, n int64) {
	t.Helper()
	waitFor(t, fmt.Sprintf("%d files read", n), 20*time.Second, func() bool {
		st := w.status(t)
		return st.Read+st.Failed == n
	})
}

// waitDone waits until no "Read file details" job is queued or running,
// and returns the last one's message.
func (w *factsWorld) waitDone(t *testing.T, jobID int64) string {
	t.Helper()
	var job map[string]any
	waitFor(t, "Read file details to finish", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/jobs/"+jsonNum(float64(jobID)), nil, &job)
		return job["status"] == "done" || job["status"] == "failed" || job["status"] == "cancelled"
	})
	if job["status"] != "done" {
		t.Fatalf("Read file details: %v", job)
	}
	return job["message"].(string)
}

func (w *factsWorld) row(t *testing.T, name string) dbgen.MediaFile {
	t.Helper()
	mf, err := w.h.app.DB.Q.GetMediaFile(context.Background(), w.ids[name])
	if err != nil {
		t.Fatal(err)
	}
	return mf
}

// treeState is every file and folder under a media folder: its size, mode,
// modified time and (for files) content hash.
func treeState(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			out[rel] = "dir " + info.Mode().String()
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out[rel] = fmt.Sprintf("file %s %d %d %s", info.Mode(), info.Size(), info.ModTime().UnixNano(), hex.EncodeToString(sum[:8]))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// sameTree fails the test if anything under the media folder was created,
// changed, renamed or removed.
func sameTree(t *testing.T, before, after map[string]string) {
	t.Helper()
	if reflect.DeepEqual(before, after) {
		return
	}
	for p, v := range after {
		if b, ok := before[p]; !ok {
			t.Errorf("created under the media folder: %s", p)
		} else if b != v {
			t.Errorf("changed under the media folder: %s (%s → %s)", p, b, v)
		}
	}
	for p := range before {
		if _, ok := after[p]; !ok {
			t.Errorf("removed from the media folder: %s", p)
		}
	}
}

var factsLibrary = []string{
	"The Long Fetch (2022) [Remux-2160p].mkv",
	"Glasswater (2025) [WEBDL-2160p][DV].mkv",
	"Meridian Line (2023) [Bluray-2160p].mkv",
	"Harbour Lights (2019) [Remux-1080p].mkv",
	"Tidewrack (2018) [Bluray-1080p].mkv",
	"Northlight (2024) [WEBDL-1080p].mkv",
	"Old Quay (1998) [HDTV-720p].mkv",
}

// TestFileFactsBackfillGentle is the backfill's main promise: "Read file
// details" fills a library StayArrwhile has never read, one file at a
// time, three a minute while Background work is Gentle (counted on the
// fake clock), shows up in System with its progress in plain words, stores
// one shape of facts for every kind of file, and changes nothing under the
// media folder.
func TestFileFactsBackfillGentle(t *testing.T) {
	t.Parallel()
	w := newFactsWorld(t, factsLibrary...)
	before := treeState(t, w.media)

	st := w.status(t)
	if st.State != "idle" || st.Paused || st.Total != 7 || st.Read != 0 || st.Pace != "gentle" || st.PerMinute != 3 ||
		st.Message != "Read 0 of 7 files · the next run reads the rest" || st.Ffprobe != "ffprobe 6.1.2-fake" {
		t.Fatalf("before = %+v", st)
	}
	// It is a schedule like the others.
	var schedules []map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/schedules", nil, &schedules), http.StatusOK)
	found := false
	for _, s := range schedules {
		if s["kind"] == "file_facts" {
			found = s["label"] == "Read file details" && s["enabled"] == true && s["intervalS"] == 86400.0
		}
	}
	if !found {
		t.Fatalf("no Read file details schedule in %v", schedules)
	}

	t0 := w.fake.Now()
	job := w.run(t)
	w.waitTried(t, 1) // the first file at once
	if st := w.status(t); st.State != "reading" || st.JobID != job || st.Message != "Read 1 of 7 files" {
		t.Fatalf("while reading = %+v", st)
	}
	for n := int64(2); n <= 7; n++ {
		// Nothing more is read until the clock says twenty seconds have gone.
		w.fake.Advance(filefacts.GentleEvery)
		w.waitTried(t, n)
		if n == 3 {
			// System · Running now shows it with a plain-words message.
			var running []map[string]any
			waitFor(t, "the running job's message", 10*time.Second, func() bool {
				w.c.do("GET", "/api/v1/system/jobs?status=running&limit=50", nil, &running)
				return len(running) == 1 && running[0]["message"] == "Read 3 of 7 files"
			})
			if running[0]["label"] != "Read file details" || running[0]["kind"] != "file_facts" || running[0]["progress"].(float64) <= 0 {
				t.Fatalf("running = %v", running)
			}
		}
	}
	if msg := w.waitDone(t, job); msg != "Read 7 of 7 files" {
		t.Fatalf("finished with %q", msg)
	}
	if st := w.status(t); st.State != "idle" || st.Read != 7 || st.Failed != 0 || st.Message != "All 7 files read" || st.JobID != 0 {
		t.Fatalf("after = %+v", st)
	}

	// One file every twenty seconds of the fake clock, in library order:
	// never more than three in any minute.
	perMinute := map[int64]int{}
	for i, name := range factsLibrary {
		mf := w.row(t, name)
		want := t0.Add(time.Duration(i) * filefacts.GentleEvery).UnixMilli()
		if mf.ProbedAt != want {
			t.Errorf("%s was read at %s, want %s", name, time.UnixMilli(mf.ProbedAt).UTC().Format("15:04:05"), time.UnixMilli(want).UTC().Format("15:04:05"))
		}
		perMinute[(mf.ProbedAt-t0.UnixMilli())/60_000]++
	}
	for minute, n := range perMinute {
		if n > 3 {
			t.Errorf("minute %d: %d files read, want at most 3", minute, n)
		}
	}
	if calls := w.prober.Calls(); len(calls) != 7 {
		t.Fatalf("ffprobe ran %d times, want 7: %v", len(calls), calls)
	}

	// One stored shape, whatever the file.
	want := map[string]struct {
		resolution, codec, audio string
		hdr                      []string
	}{
		"The Long Fetch (2022) [Remux-2160p].mkv": {"2160p", "HEVC", "TrueHD 7.1 Atmos", []string{"Dolby Vision", "HDR10"}},
		"Glasswater (2025) [WEBDL-2160p][DV].mkv": {"2160p", "HEVC", "DD+ 5.1 Atmos", []string{"Dolby Vision"}},
		"Meridian Line (2023) [Bluray-2160p].mkv": {"2160p", "HEVC", "DTS-HD MA 5.1", []string{"HDR10"}},
		"Harbour Lights (2019) [Remux-1080p].mkv": {"1080p", "H.264", "TrueHD 7.1 Atmos", nil},
		"Tidewrack (2018) [Bluray-1080p].mkv":     {"1080p", "H.264", "DTS-HD MA 5.1", nil},
		"Northlight (2024) [WEBDL-1080p].mkv":     {"1080p", "H.264", "DD+ 5.1", nil},
		"Old Quay (1998) [HDTV-720p].mkv":         {"720p", "H.264", "DD+ 5.1", nil},
	}
	for name, c := range want {
		mf := w.row(t, name)
		f := mediainfo.Decode(mf.MediainfoJson)
		fi, _ := os.Stat(w.paths[name])
		if f.Source() != mediainfo.FromFile || f.Video == nil || f.Video.Resolution() != c.resolution || f.Video.Codec != c.codec ||
			!reflect.DeepEqual(f.Video.HDR, c.hdr) {
			t.Errorf("%s: facts = %+v (video %+v)", name, f, f.Video)
			continue
		}
		if m, _ := f.MainAudio(); m.Words() != c.audio {
			t.Errorf("%s: audio = %q, want %q", name, m.Words(), c.audio)
		}
		if f.Size != fi.Size() || f.Mtime != fi.ModTime().UnixMilli() || mf.ProbeSize != fi.Size() || mf.ProbeMtime != fi.ModTime().UnixMilli() ||
			mf.ProbeError != "" || mf.ProbeTries != 0 || f.ProbedAt != mf.ProbedAt {
			t.Errorf("%s: bookkeeping = %+v / %+v", name, mf, f)
		}
	}

	// Run again: every file is unchanged, so none is read again.
	if msg := w.waitDone(t, w.run(t)); msg != "Nothing new to read · Read 7 of 7 files" {
		t.Fatalf("second run finished with %q", msg)
	}
	if calls := w.prober.Calls(); len(calls) != 7 {
		t.Fatalf("a second run read files again: %v", calls)
	}

	// Strictly read-only on the media.
	sameTree(t, before, treeState(t, w.media))
}

// TestFileFactsNormalPace: with Background work set to Normal the gap is
// two seconds, still one file at a time.
func TestFileFactsNormalPace(t *testing.T) {
	t.Parallel()
	w := newFactsWorld(t, factsLibrary[:5]...)
	before := treeState(t, w.media)
	var sys map[string]any
	expect(t, w.c.do("GET", "/api/v1/system/settings", nil, &sys), http.StatusOK)
	sys["backgroundWork"] = "normal"
	expect(t, w.c.do("PUT", "/api/v1/system/settings", sys, nil), http.StatusOK)
	if st := w.status(t); st.Pace != "normal" || st.PerMinute != 30 {
		t.Fatalf("status = %+v", st)
	}
	t0 := w.fake.Now()
	job := w.run(t)
	w.waitTried(t, 1)
	for n := int64(2); n <= 5; n++ {
		w.fake.Advance(filefacts.NormalEvery)
		w.waitTried(t, n)
	}
	w.waitDone(t, job)
	for i, name := range factsLibrary[:5] {
		if got, want := w.row(t, name).ProbedAt, t0.Add(time.Duration(i)*filefacts.NormalEvery).UnixMilli(); got != want {
			t.Errorf("%s was read %d ms after the start, want %d", name, got-t0.UnixMilli(), want-t0.UnixMilli())
		}
	}
	sameTree(t, before, treeState(t, w.media))
}

// TestFileFactsSurvivesRestart: a restart half-way carries on where the
// job stopped. Each file is read once in all, not from the top again.
func TestFileFactsSurvivesRestart(t *testing.T) {
	t.Parallel()
	w := newFactsWorld(t, factsLibrary...)
	before := treeState(t, w.media)
	w.run(t)
	w.waitTried(t, 1)
	for n := int64(2); n <= 3; n++ {
		w.fake.Advance(filefacts.GentleEvery)
		w.waitTried(t, n)
	}

	w.restart(t) // the job was running: the queue starts it again
	if st := w.status(t); st.Total != 7 || st.Read < 3 {
		t.Fatalf("after the restart = %+v", st)
	}
	w.waitTried(t, 4) // straight on to the fourth file
	for n := int64(5); n <= 7; n++ {
		w.fake.Advance(filefacts.GentleEvery)
		w.waitTried(t, n)
	}
	waitFor(t, "the job to finish", 20*time.Second, func() bool {
		st := w.status(t)
		return st.State == "idle" && st.JobID == 0
	})
	if st := w.status(t); st.Message != "All 7 files read" {
		t.Fatalf("after = %+v", st)
	}
	var want []string
	for _, n := range factsLibrary {
		want = append(want, w.paths[n])
	}
	if calls := w.prober.Calls(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("ffprobe read:\n%s\nwant each file once, in order:\n%s", strings.Join(calls, "\n"), strings.Join(want, "\n"))
	}
	sameTree(t, before, treeState(t, w.media))
}

// TestFileFactsSharesReadsWithOthers: there is one reader. A file that an
// import's own read (or a subtitle search) gets to while "Read file
// details" waits its turn is not read twice, and the job doesn't sit out
// the wait for it: it finishes with the clock standing still.
func TestFileFactsSharesReadsWithOthers(t *testing.T) {
	t.Parallel()
	w := newFactsWorld(t, factsLibrary[:3]...)
	before := treeState(t, w.media)
	ctx := context.Background()
	job := w.run(t)
	w.waitTried(t, 1) // the job now waits twenty seconds for the second file's turn
	for _, name := range factsLibrary[1:3] {
		f, err := w.h.app.FileFacts.Read(ctx, w.ids[name]) // as the import's read and the subtitle service do
		if err != nil || f.Source() != mediainfo.FromFile {
			t.Fatalf("%s: %+v, %v", name, f, err)
		}
		// And asking again reads nothing.
		if _, err := w.h.app.FileFacts.Read(ctx, w.ids[name]); err != nil {
			t.Fatal(err)
		}
	}
	if msg := w.waitDone(t, job); msg != "Read 3 of 3 files" {
		t.Fatalf("finished with %q", msg)
	}
	var want []string
	for _, n := range factsLibrary[:3] {
		want = append(want, w.paths[n])
	}
	if calls := w.prober.Calls(); !reflect.DeepEqual(calls, want) {
		t.Fatalf("ffprobe read %v, want each file once: %v", calls, want)
	}
	sameTree(t, before, treeState(t, w.media))
}

// TestFileFactsPauseAndResume: the owner can pause "Read file details".
// It stops after the file it is on and stays stopped (a scheduled run
// reads nothing, a restart keeps it paused) until Resume carries on.
func TestFileFactsPauseAndResume(t *testing.T) {
	t.Parallel()
	w := newFactsWorld(t, factsLibrary[:5]...)
	before := treeState(t, w.media)
	job := w.run(t)
	w.waitTried(t, 1)

	var st factsStatus
	expect(t, w.c.do("POST", "/api/v1/system/file-facts/pause", nil, &st), http.StatusOK)
	if !st.Paused || st.State != "paused" || st.Message != "Paused · read 1 of 5 files" {
		t.Fatalf("paused = %+v", st)
	}
	if msg := w.waitDone(t, job); msg != "Paused · read 1 of 5 files" {
		t.Fatalf("the paused job finished with %q", msg)
	}
	// Time passes and the schedule comes round: nothing is read.
	w.fake.Advance(25 * time.Hour)
	if msg := w.waitDone(t, w.run(t)); msg != "Paused · read 1 of 5 files" {
		t.Fatalf("a run while paused finished with %q", msg)
	}
	// The pause survives a restart.
	w.restart(t)
	if st := w.status(t); !st.Paused || st.State != "paused" || st.Read != 1 {
		t.Fatalf("after a restart = %+v", st)
	}
	w.waitDone(t, w.run(t))
	if calls := w.prober.Calls(); len(calls) != 1 {
		t.Fatalf("files read while paused: %v", calls)
	}

	// Resume carries on at once, with the second file.
	expect(t, w.c.do("POST", "/api/v1/system/file-facts/resume", nil, &st), http.StatusOK)
	if st.Paused {
		t.Fatalf("resumed = %+v", st)
	}
	w.waitTried(t, 2)
	for n := int64(3); n <= 5; n++ {
		w.fake.Advance(filefacts.GentleEvery)
		w.waitTried(t, n)
	}
	waitFor(t, "the job to finish", 20*time.Second, func() bool {
		st := w.status(t)
		return st.State == "idle" && st.JobID == 0 && st.Message == "All 5 files read"
	})
	if calls := w.prober.Calls(); len(calls) != 5 {
		t.Fatalf("ffprobe ran %d times, want 5: %v", len(calls), calls)
	}
	sameTree(t, before, treeState(t, w.media))
}

// TestFileFactsBrokenMissingAndChanged: a file ffprobe can't read gets its
// error in plain words and is tried again only after a long while (three
// times in all) or when it changes; a file that isn't on disk is skipped
// without an error; a file that changed is read again.
func TestFileFactsBrokenMissingAndChanged(t *testing.T) {
	t.Parallel()
	w := newFactsWorld(t, "Northlight (2024) [WEBDL-1080p].mkv", "Unreadable Tide (2020) [WEBDL-1080p].mkv")
	w.add(t, "Gone Ashore (2021) [WEBDL-1080p].mkv", false) // in the library, not on disk
	w.add(t, "Harbour Lights (2019) [Remux-1080p].mkv", true)
	before := treeState(t, w.media)
	const good, broken, gone, last = "Northlight (2024) [WEBDL-1080p].mkv", "Unreadable Tide (2020) [WEBDL-1080p].mkv",
		"Gone Ashore (2021) [WEBDL-1080p].mkv", "Harbour Lights (2019) [Remux-1080p].mkv"

	job := w.run(t)
	w.waitTried(t, 1)
	w.fake.Advance(filefacts.GentleEvery)
	w.waitTried(t, 2)
	w.fake.Advance(filefacts.GentleEvery)
	w.waitTried(t, 3)
	if msg := w.waitDone(t, job); msg != "Read 2 of 4 files · 1 couldn't be read · 1 not on disk" {
		t.Fatalf("finished with %q", msg)
	}
	st := w.status(t)
	if st.Total != 4 || st.Read != 2 || st.Failed != 1 || st.Message != "Read 2 of 4 files · 1 couldn't be read · the next run reads the rest" {
		t.Fatalf("status = %+v", st)
	}
	const why = "ffprobe couldn't read the file: Invalid data found when processing input"
	if mf := w.row(t, broken); mf.ProbeError != why || mf.ProbeTries != 1 || mediainfo.Decode(mf.MediainfoJson).ProbeError != why {
		t.Fatalf("the broken file = %+v", mf)
	}
	if mf := w.row(t, gone); mf.ProbedAt != 0 || mf.ProbeError != "" || mf.MediainfoJson != "{}" {
		t.Fatalf("the missing file = %+v", mf)
	}

	runs := func(wantCalls int, what string) {
		t.Helper()
		w.waitDone(t, w.run(t))
		if calls := w.prober.Calls(); len(calls) != wantCalls {
			t.Fatalf("%s: ffprobe has run %d times, want %d: %v", what, len(calls), wantCalls, calls)
		}
	}
	runs(3, "straight away again")
	w.fake.Advance(29 * 24 * time.Hour)
	runs(3, "29 days on")
	w.fake.Advance(2 * 24 * time.Hour)
	runs(4, "a month on, the broken file gets a second try")
	if mf := w.row(t, broken); mf.ProbeTries != 2 {
		t.Fatalf("tries = %d, want 2", mf.ProbeTries)
	}
	w.fake.Advance(31 * 24 * time.Hour)
	runs(5, "another month on, a third")
	w.fake.Advance(365 * 24 * time.Hour)
	runs(5, "a year on, no fourth try for the same file")
	if mf := w.row(t, broken); mf.ProbeTries != 3 || mf.ProbeError != why {
		t.Fatalf("the broken file after three tries = %+v", mf)
	}
	// Nothing StayArrwhile did so far touched the media folder.
	sameTree(t, before, treeState(t, w.media))

	// The owner replaces a file (here, the test does): it is read again.
	if err := os.WriteFile(w.paths[good], []byte("a different, longer stand-in for the upgraded video"), 0o644); err != nil {
		t.Fatal(err)
	}
	// And the missing one comes back.
	if err := os.MkdirAll(filepath.Dir(w.paths[gone]), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.paths[gone], []byte("back from the bin"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := treeState(t, w.media)
	job = w.run(t)
	waitFor(t, "the changed file's read", 20*time.Second, func() bool { return len(w.prober.Calls()) == 6 })
	w.fake.Advance(filefacts.GentleEvery)
	if msg := w.waitDone(t, job); msg != "Read 3 of 4 files · 1 couldn't be read" {
		t.Fatalf("finished with %q", msg)
	}
	fi, _ := os.Stat(w.paths[good])
	if mf := w.row(t, good); mf.ProbeSize != fi.Size() || mediainfo.Decode(mf.MediainfoJson).Size != fi.Size() {
		t.Fatalf("the replaced file = %+v", mf)
	}
	if mf := w.row(t, gone); mf.ProbedAt == 0 || mediainfo.Decode(mf.MediainfoJson).Source() != mediainfo.FromFile {
		t.Fatalf("the file that came back = %+v", mf)
	}
	_ = last
	sameTree(t, now, treeState(t, w.media))
}

// TestFileFactsWithoutFFprobe: with ffprobe missing nothing is read and no
// error is recorded against any file; System says why, Health says why
// with a next step, and the job ends at once instead of failing.
func TestFileFactsWithoutFFprobe(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	w := &factsWorld{dir: dir, media: filepath.Join(dir, "media"), fake: clock.NewFake(time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)),
		prober: &fakeprobe.Prober{}, ids: map[string]int64{}, paths: map[string]string{}}
	w.prober.SetMissing(true)
	w.boot(t)
	createOwner(t, w.c)

	// With no files yet, the one Health line speaks only of what subtitles
	// lose (a fresh install has a subtitle profile in use).
	var checks []struct{ ID, Title, Detail, Tone, State string }
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	lines := 0
	for _, c := range checks {
		if c.ID == "ffprobe" || c.ID == "subtitles-ffprobe" {
			lines++
			if strings.Contains(c.Detail, "file details") || !strings.HasPrefix(c.Detail, "ffprobe isn't installed: subtitles inside video files") {
				t.Fatalf("health with no files to read = %+v", c)
			}
		}
	}
	if lines != 1 {
		t.Fatalf("%d ffprobe lines in Health, want one: %+v", lines, checks)
	}
	for _, n := range factsLibrary[:3] {
		w.add(t, n, true)
	}
	before := treeState(t, w.media)
	st := w.status(t)
	if st.State != "unavailable" || st.FfprobeError != "ffprobe isn't installed" || st.Ffprobe != "" ||
		st.Message != "ffprobe isn't installed, so files can't be read. Their details come from release names." {
		t.Fatalf("status = %+v", st)
	}
	if msg := w.waitDone(t, w.run(t)); msg != "ffprobe isn't installed, so no file was read. File details come from release names until it is." {
		t.Fatalf("finished with %q", msg)
	}
	for _, n := range factsLibrary[:3] {
		if mf := w.row(t, n); mf.ProbedAt != 0 || mf.ProbeError != "" || mf.ProbeTries != 0 || mf.MediainfoJson != "{}" {
			t.Fatalf("%s was marked: %+v", n, mf)
		}
	}
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	// With files in the library the same single line covers both uses,
	// with a next step.
	lines = 0
	for _, c := range checks {
		if c.ID != "ffprobe" && c.ID != "subtitles-ffprobe" {
			continue
		}
		lines++
		if c.Tone != "warn" || c.State != "▲ Missing" || c.Title != "ffprobe isn't available" ||
			!strings.HasPrefix(c.Detail, "ffprobe isn't installed: file details") || !strings.Contains(c.Detail, "come from release names, and subtitles inside video files") ||
			!strings.Contains(c.Detail, "install FFmpeg, or set STAYARR_FFPROBE") {
			t.Fatalf("health = %+v", c)
		}
	}
	if lines != 1 {
		t.Fatalf("%d ffprobe lines in Health, want one: %+v", lines, checks)
	}
	sameTree(t, before, treeState(t, w.media))
}

// blockingLink holds an import at the moment it places its file.
type blockingLink struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func (b *blockingLink) link(oldname, newname string) error {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return os.Link(oldname, newname)
}

// TestFileFactsWaitsForImports: while an import is placing files, "Read
// file details" reads nothing, however much time passes; it carries on
// when the import is done. The import reads its own file once, before it
// places it (item 174's audio check), and that read is the file's: it
// isn't read again.
func TestFileFactsWaitsForImports(t *testing.T) {
	t.Parallel()
	fake := clock.NewFake(fixtureNow)
	prober := &fakeprobe.Prober{}
	hold := &blockingLink{started: make(chan struct{}), release: make(chan struct{})}
	w := newFilmWorld(t, northlightReleases, func(o *app.Options) {
		o.Clock = fake
		o.SubtitleProber = prober
		o.FileFactsPoll = time.Millisecond
		o.Link = hold.link
	})
	w.torznab.Now = fake.Now
	a := w.h.app
	ctx := context.Background()

	// A library file StayArrwhile has never read.
	old := filepath.Join(w.media, "films", "Tidewrack (2018)", "Tidewrack (2018) [Bluray-1080p].mkv")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("not a real video"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "film", ItemID: 9999, Path: filepath.ToSlash(old), Size: 16,
		QualityID: 7, LanguagesJson: "[]", MediainfoJson: "{}", DateAdded: fake.Now().UnixMilli()}); err != nil {
		t.Fatal(err)
	}

	// Northlight is grabbed and its import starts, and is held there.
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{
		"tmdbId": 812001, "profileId": w.profiles["Best Quality"], "monitored": true, "search": true}, nil), http.StatusCreated)
	select {
	case <-hold.started:
	case <-time.After(30 * time.Second):
		t.Fatalf("the import never started\n%s", filterLogs(w.h.logs))
	}
	if !a.Importer.Active() {
		t.Fatal("the importer doesn't say an import is running")
	}

	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/system/schedules/file_facts/run", nil, &job), http.StatusAccepted)
	var st factsStatus
	waitFor(t, "Read file details to wait for the import", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/file-facts", nil, &st)
		return st.State == "waiting"
	})
	if st.Message != "Waiting for an import to finish · read 0 of 1 file" {
		t.Fatalf("waiting = %+v", st)
	}
	// Ten minutes pass: at three files a minute it would be long done.
	for i := 0; i < 10; i++ {
		fake.Advance(time.Minute)
		w.c.do("GET", "/api/v1/system/file-facts", nil, &st)
		if st.State != "waiting" || st.Read != 0 {
			t.Fatalf("minute %d of the import: %+v", i+1, st)
		}
	}
	// The import's own read of what it is placing, and nothing else.
	during := prober.Calls()
	if len(during) != 1 || during[0] == old || !strings.HasPrefix(filepath.Base(during[0]), "Northlight.2024.2160p") {
		close(hold.release) // a failure lets the import go rather than leave the app's shutdown waiting on it
		t.Fatalf("files read during the import: %v", during)
	}

	close(hold.release) // the import finishes
	waitFor(t, "both files read after the import", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/file-facts", nil, &st)
		return st.Total == 2 && st.Read == 2
	})
	// The job may be pacing itself before looking at the film that just
	// arrived (which the import's own read has already covered).
	fake.Advance(filefacts.GentleEvery)
	waitFor(t, "Read file details to finish", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/file-facts", nil, &st)
		return st.State == "idle" && st.JobID == 0
	})
	if a.Importer.Active() {
		t.Fatal("the importer still says an import is running")
	}
	calls := prober.Calls()
	sort.Strings(calls)
	want := []string{during[0], old}
	sort.Strings(want)
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("ffprobe read %v, want each of %v once", calls, want)
	}
}

func factsCopy(t *testing.T, w *filmWorld, filmID float64) map[string]any {
	t.Helper()
	var film map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(filmID), nil, &film), http.StatusOK)
	c, _ := film["copy"].(map[string]any)
	return c
}

func strs(v any) []string {
	out := []string{}
	list, _ := v.([]any)
	for _, x := range list {
		out = append(out, x.(string))
	}
	return out
}

// TestImportedFilmGetsItsFacts: a film StayArrwhile imports has its file's
// facts within a minute, read off the import's path, and "your copy" says
// what it is in words: from the file, with the indexer it came from.
func TestImportedFilmGetsItsFacts(t *testing.T) {
	t.Parallel()
	prober := &fakeprobe.Prober{}
	w := newFilmWorld(t, northlightReleases, func(o *app.Options) { o.SubtitleProber = prober })
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{
		"tmdbId": 812001, "profileId": w.profiles["Best Quality"], "monitored": true, "search": true}, &film), http.StatusCreated)
	if film["copy"] != nil {
		t.Fatalf("a film with no file has a copy: %v", film["copy"])
	}
	id := film["id"].(float64)
	var c map[string]any
	waitFor(t, "the imported film's facts", 30*time.Second, func() bool {
		c = factsCopy(t, w, id)
		return c != nil && c["factsFrom"] == "file"
	})
	folder := filepath.ToSlash(filepath.Join(w.media, "films", "Northlight (2024)"))
	for k, want := range map[string]any{
		"quality": "Remux-2160p", "source": "Blu-ray remux", "resolution": "2160p", "videoCodec": "HEVC", "audio": "TrueHD 7.1 Atmos",
		"releaseGroup": "FraMeSToR", "cutoffMet": true, "fileName": "Northlight (2024) [Remux-2160p].mkv", "folder": folder,
		"importedFrom": "Lighthouse", "probeError": "", "runtimeS": 8881.0,
	} {
		if c[k] != want {
			t.Errorf("copy.%s = %v, want %v", k, c[k], want)
		}
	}
	if got := strs(c["hdr"]); !reflect.DeepEqual(got, []string{"Dolby Vision", "HDR10"}) {
		t.Errorf("copy.hdr = %v", got)
	}
	if got := strs(c["languages"]); !reflect.DeepEqual(got, []string{"English"}) {
		t.Errorf("copy.languages = %v", got)
	}
	tracks := c["audioTracks"].([]any)
	if len(tracks) != 2 || tracks[0].(map[string]any)["format"] != "TrueHD 7.1 Atmos" || tracks[0].(map[string]any)["language"] != "English" ||
		tracks[0].(map[string]any)["default"] != true || tracks[1].(map[string]any)["format"] != "DD 5.1" {
		t.Errorf("copy.audioTracks = %v", tracks)
	}
	if len(c["subtitles"].([]any)) != 0 {
		t.Errorf("copy.subtitles = %v", c["subtitles"])
	}
	importedAt, probedAt := c["importedAt"].(float64), c["probedAt"].(float64)
	if probedAt < importedAt || probedAt-importedAt > 60_000 {
		t.Errorf("read %v ms after the import, want within a minute", probedAt-importedAt)
	}
	fi, err := os.Stat(filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Remux-2160p].mkv"))
	if err != nil || c["size"].(float64) != float64(fi.Size()) || c["fileId"].(float64) <= 0 {
		t.Errorf("copy.size / fileId = %v / %v (%v)", c["size"], c["fileId"], err)
	}
	if calls := prober.Calls(); len(calls) != 1 {
		t.Errorf("ffprobe ran %d times for one import: %v", len(calls), calls)
	}
}

// TestImportWithoutFFprobe: a missing ffprobe never blocks or fails an
// import. The film is on disk, "your copy" says what the release name says
// (and that it is from the name), and Health says why.
func TestImportWithoutFFprobe(t *testing.T) {
	t.Parallel()
	prober := &fakeprobe.Prober{}
	prober.SetMissing(true)
	w := newFilmWorld(t, northlightReleases, func(o *app.Options) { o.SubtitleProber = prober })
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{
		"tmdbId": 812001, "profileId": w.profiles["Best Quality"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := film["id"].(float64)
	waitFor(t, "the import", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+jsonNum(id), nil, &film)
		return film["state"] == "ondisk"
	})
	// The read after the import was tried and ended quietly.
	var jobs []map[string]any
	waitFor(t, "the file details job", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &jobs)
		for _, j := range jobs {
			if j["kind"] == "file_facts_files" && j["status"] == "done" {
				return strings.HasPrefix(j["message"].(string), "ffprobe isn't installed, so the new files weren't read")
			}
		}
		return false
	})
	c := factsCopy(t, w, id)
	// "Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR"
	for k, want := range map[string]any{
		"factsFrom": "name", "quality": "Remux-2160p", "source": "Blu-ray remux", "resolution": "2160p", "videoCodec": "HEVC",
		"audio": "TrueHD 7.1 Atmos", "importedFrom": "Lighthouse", "probedAt": 0.0, "probeError": "", "runtimeS": 0.0,
	} {
		if c[k] != want {
			t.Errorf("copy.%s = %v, want %v", k, c[k], want)
		}
	}
	if got := strs(c["hdr"]); !reflect.DeepEqual(got, []string{"HDR"}) {
		t.Errorf("copy.hdr = %v", got)
	}
	if len(c["audioTracks"].([]any)) != 0 || len(c["subtitles"].([]any)) != 0 {
		t.Errorf("tracks from a name: %v / %v", c["audioTracks"], c["subtitles"])
	}
	var checks []struct{ ID, Detail string }
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	found := false
	for _, h := range checks {
		found = found || (h.ID == "ffprobe" && strings.Contains(h.Detail, "file details"))
	}
	if !found {
		t.Fatalf("Health doesn't say ffprobe is missing: %+v", checks)
	}
	if calls := prober.Calls(); len(calls) != 0 {
		t.Fatalf("a missing ffprobe read files: %v", calls)
	}
}

// TestEpisodeCopies: every episode with a file carries "your copy" in the
// episode list, read once for the series: here from the release name (this
// world's stand-in ffprobe gives no video facts), with the subtitle that
// was downloaded beside it and the indexer it came from.
func TestEpisodeCopies(t *testing.T) {
	t.Parallel()
	w := newSubWorld(t, []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}},
		[]testfakes.OSSub{{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3, Count: 120,
			Content: testfakes.FakeSRT("Salt in the Wiring", 0)}})
	file := "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv"
	id, video := w.importEpisode(t, "S02E03", file)
	srt := strings.TrimSuffix(video, ".mkv") + ".en.srt"
	waitFor(t, "the English subtitle", 20*time.Second, func() bool { _, err := os.Stat(srt); return err == nil })
	var c map[string]any
	waitFor(t, "the episode's copy with its subtitle", 20*time.Second, func() bool {
		eps := w.episodes(t, id)
		c, _ = eps["S02E03"]["copy"].(map[string]any)
		if other := eps["S02E04"]; other != nil && other["copy"] != nil {
			t.Fatalf("an episode without a file has a copy: %v", other["copy"])
		}
		return c != nil && len(c["subtitles"].([]any)) == 1
	})
	for k, want := range map[string]any{
		"factsFrom": "name", "quality": "WEBDL-1080p", "source": "WEB-DL", "resolution": "1080p", "videoCodec": "H.264", "audio": "DD+ 5.1",
		"releaseGroup": "HARBOUR", "fileName": file, "importedFrom": "Lighthouse",
	} {
		if c[k] != want {
			t.Errorf("copy.%s = %v, want %v", k, c[k], want)
		}
	}
	sub := c["subtitles"].([]any)[0].(map[string]any)
	if sub["language"] != "English" || sub["where"] != "sidecar" || sub["format"] != "SRT" || sub["forced"] != false {
		t.Errorf("copy.subtitles[0] = %v", sub)
	}
}

// checkMigratedCopies is called by TestImportLinksFilesInPlace once the
// import from Radarr and Sonarr has finished: files they brought over show
// their own reading of each file ("factsFrom: import") and where the file
// came from, before StayArrwhile has read anything itself.
func checkMigratedCopies(t *testing.T, c *rc, d *db.DB) {
	t.Helper()
	// Sonarr's mediaInfo is kept for every episode file, as Radarr's is.
	files := countRows(t, d, "SELECT COUNT(*) FROM media_files WHERE kind = 'episode'")
	if kept := countRows(t, d, `SELECT COUNT(*) FROM media_files WHERE kind = 'episode' AND mediainfo_json LIKE '%"videoCodec"%'`); kept != files {
		t.Errorf("%d of %d episode files kept Sonarr's mediaInfo", kept, files)
	}
	if read := countRows(t, d, "SELECT COUNT(*) FROM media_files WHERE probed_at > 0 OR probe_error <> ''"); read != 0 {
		t.Errorf("the import read %d files itself; it only links them", read)
	}
	filmID := countRows(t, d, "SELECT id FROM films WHERE file_id IS NOT NULL ORDER BY id LIMIT 1")
	var film struct{ Copy map[string]any }
	c.must("GET", fmt.Sprintf("/api/v1/films/%d", filmID), nil, &film, http.StatusOK)
	for k, want := range map[string]any{
		"factsFrom": "import", "importedFrom": "Radarr", "resolution": "1080p", "videoCodec": "H.264", "audio": "DD+ 5.1", "runtimeS": 6730.0, "probedAt": 0.0,
	} {
		if film.Copy[k] != want {
			t.Errorf("a film from Radarr: copy.%s = %v, want %v", k, film.Copy[k], want)
		}
	}
	seriesID := countRows(t, d, `SELECT e.series_id FROM episodes e JOIN media_files m ON m.id = e.file_id JOIN series s ON s.id = e.series_id
		WHERE s.profile_id = (SELECT id FROM quality_profiles WHERE name = 'UHD-2160p') ORDER BY e.series_id LIMIT 1`)
	var eps []struct {
		Label string
		Copy  map[string]any
	}
	c.must("GET", fmt.Sprintf("/api/v1/series/%d/episodes", seriesID), nil, &eps, http.StatusOK)
	checked := 0
	for _, e := range eps {
		if e.Copy == nil {
			continue
		}
		checked++
		for k, want := range map[string]any{
			"factsFrom": "import", "importedFrom": "Sonarr", "quality": "WEBDL-2160p", "source": "WEB-DL", "resolution": "2160p", "videoCodec": "HEVC",
			"audio": "DD+ 5.1 Atmos", "runtimeS": 3120.0,
		} {
			if e.Copy[k] != want {
				t.Errorf("%s from Sonarr: copy.%s = %v, want %v", e.Label, k, e.Copy[k], want)
			}
		}
		if got := strs(e.Copy["hdr"]); !reflect.DeepEqual(got, []string{"Dolby Vision", "HDR10"}) {
			t.Errorf("%s from Sonarr: copy.hdr = %v", e.Label, got)
		}
		subs, _ := e.Copy["subtitles"].([]any)
		if len(subs) != 1 || subs[0].(map[string]any)["language"] != "English" || subs[0].(map[string]any)["where"] != "embedded" {
			t.Errorf("%s from Sonarr: copy.subtitles = %v", e.Label, subs)
		}
	}
	if checked == 0 {
		t.Errorf("series %d has no episode with a copy", seriesID)
	}
}
