package app_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/subtitles"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// fakeProber stands in for ffprobe: tracks by a word in the file name.
type fakeProber struct {
	mu     sync.Mutex
	tracks map[string][]subtitles.Track
	// audio are audio tracks by a word of the file name (item 174).
	audio map[string][]mediainfo.AudioTrack
	calls int
}

func (p *fakeProber) Version(context.Context) (string, error) { return "ffprobe 6.1.2", nil }

func (p *fakeProber) Probe(_ context.Context, path string) (subtitles.Probe, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	// A file is read under its download's name too (item 174's audio
	// check, before it is placed), so words match whatever separates them.
	name := strings.NewReplacer(".", " ", "_", " ").Replace(filepath.Base(path))
	out := subtitles.Probe{Audio: 1, Duration: 2612}
	for word, ts := range p.tracks {
		if strings.Contains(name, word) {
			out.Subtitles = append(out.Subtitles, ts...)
		}
	}
	for word, as := range p.audio {
		if strings.Contains(name, word) {
			out.AudioTracks = append(out.AudioTracks, as...)
		}
	}
	return out, nil
}

// fakeSyncer stands in for alass: it moves every cue by shift, or fails
// with fail. With gate set it waits for the test before finishing.
type fakeSyncer struct {
	mu    sync.Mutex
	shift time.Duration
	fail  string
	gate  chan struct{}
	calls int
	// files are the work files each sync read and wrote (item 64).
	files []string
}

func (s *fakeSyncer) Version(context.Context) (string, error) { return "alass 2.0.0", nil }

func (s *fakeSyncer) set(shift time.Duration, fail string) {
	s.mu.Lock()
	s.shift, s.fail = shift, fail
	s.mu.Unlock()
}

func (s *fakeSyncer) Sync(ctx context.Context, video, in, out string) error {
	s.mu.Lock()
	s.calls++
	s.files = append(s.files, in, out)
	gate, shift, fail := s.gate, s.shift, s.fail
	s.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	if fail != "" {
		return errors.New(fail)
	}
	b, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	cues, err := subtitles.ParseSRT(b)
	if err != nil {
		return err
	}
	return os.WriteFile(out, subtitles.FormatSRT(subtitles.Shift(cues, shift)), 0o600)
}

type subWorld struct {
	*seriesWorld
	os     *testfakes.OpenSubtitles
	prober *fakeProber
	syncer *fakeSyncer
}

const saltRelease = "Undertow.S02E03.Salt.in.the.Wiring.1080p.WEB-DL.DDP5.1.H.264-HARBOUR"

// newSubWorld is a series world with a fake OpenSubtitles.com, fake
// ffprobe and fake alass, the provider set up, and the default "English"
// subtitle profile.
func newSubWorld(t *testing.T, releases []testfakes.Release, subs []testfakes.OSSub) *subWorld {
	t.Helper()
	sw := &subWorld{prober: &fakeProber{tracks: map[string][]subtitles.Track{}}, syncer: &fakeSyncer{shift: -420 * time.Millisecond}}
	sw.os = testfakes.NewOpenSubtitles("fake-os-key", map[string]string{"harbourh": "os-pass"}, subs, "127.0.0.1:0")
	t.Cleanup(sw.os.Close)
	sw.seriesWorld = newSeriesWorldWith(t, releases, func(o *app.Options) {
		o.OpenSubtitlesURL = sw.os.BaseURL()
		o.SubtitleProber = sw.prober
		o.SubtitleSyncer = sw.syncer
	})
	sw.os.Now = sw.clock.Now
	var prov map[string]any
	expect(t, sw.c.do("PUT", "/api/v1/subtitles/providers/opensubtitles", map[string]any{
		"enabled": true, "username": "harbourh", "apiKey": "fake-os-key", "password": "os-pass"}, &prov), http.StatusOK)
	if prov["configured"] != true || prov["apiKeyLast4"] != "-key" || prov["passwordSet"] != true {
		t.Fatalf("provider = %v", prov)
	}
	expect(t, sw.c.do("POST", "/api/v1/subtitles/providers/opensubtitles/test", nil, &prov), http.StatusOK)
	if prov["status"] != "ok" || prov["quotaRemaining"] != 20.0 || prov["quotaTotal"] != 20.0 {
		t.Fatalf("tested provider = %v", prov)
	}
	return sw
}

// importEpisode adds Undertow, searches one episode and waits for the file.
func (w *subWorld) importEpisode(t *testing.T, label, file string) (float64, string) {
	t.Helper()
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "none"})
	id := sr["id"].(float64)
	ep := w.episodes(t, id)[label]
	expect(t, w.c.do("PUT", "/api/v1/episodes/"+jsonNum(ep["id"].(float64)), map[string]any{"monitored": true}, nil), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/series/"+jsonNum(id)+"/search", map[string]any{"episodeIds": []float64{ep["id"].(float64)}}, nil), http.StatusAccepted)
	dest := filepath.Join(w.media, "tv", "Undertow (2025)", "Season 02", file)
	waitFor(t, "the episode import", 20*time.Second, func() bool { _, err := os.Stat(dest); return err == nil })
	// The file lands a moment before the import's transaction commits.
	waitFor(t, "the episode on disk", 10*time.Second, func() bool { return w.episodes(t, id)[label]["state"] == "ondisk" })
	return id, dest
}

func (w *subWorld) itemSubs(t *testing.T, kind string, id float64) map[string]any {
	t.Helper()
	var out map[string]any
	expect(t, w.c.do("GET", "/api/v1/subtitles/items/"+kind+"/"+jsonNum(id), nil, &out), http.StatusOK)
	return out
}

// track finds the file's track for lang (state, detail…).
func track(t *testing.T, item map[string]any, file, lang string) map[string]any {
	t.Helper()
	if tm := findTrack(item, file, lang); tm != nil {
		return tm
	}
	t.Fatalf("no %s track for %s in %v", lang, file, item)
	return nil
}

func findTrack(item map[string]any, file, lang string) map[string]any {
	for _, f := range item["files"].([]any) {
		fm := f.(map[string]any)
		if !strings.Contains(fm["path"].(string), file) {
			continue
		}
		for _, tr := range fm["tracks"].([]any) {
			if tm := tr.(map[string]any); tm["lang"] == lang && tm["forced"] == false {
				return tm
			}
		}
	}
	return nil
}

func health(t *testing.T, c *client) []map[string]any {
	t.Helper()
	var hs []map[string]any
	expect(t, c.do("GET", "/api/v1/system/health", nil, &hs), http.StatusOK)
	return hs
}

func healthItem(hs []map[string]any, id string) map[string]any {
	for _, h := range hs {
		if h["id"] == id {
			return h
		}
	}
	return nil
}

// TestSaltInTheWiringGetsEnglishSubtitles is checklist item 1: importing
// Undertow S02E03 "Salt in the Wiring" triggers an English search →
// download → sync → "…en.srt" next to the video, and Activity shows the
// Subtitles stage while it works.
func TestSaltInTheWiringGetsEnglishSubtitles(t *testing.T) {
	w := newSubWorld(t, []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}},
		[]testfakes.OSSub{
			{FileID: 301, Language: "en", Release: "Undertow.S02E03.720p.HDTV.x264-FGT", ParentTMDbID: 91001, Season: 2, Episode: 3, Count: 4000},
			{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3, Count: 120,
				Content: testfakes.FakeSRT("Salt in the Wiring", 0)},
			{FileID: 303, Language: "fr", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3},
		})
	t.Parallel()
	w.syncer.gate = make(chan struct{})
	ev := w.events(t)

	file := "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv"
	id, video := w.importEpisode(t, "S02E03", file)

	// While alass works, Activity's Subtitles stage shows it.
	var act map[string]any
	waitFor(t, "the Subtitles stage", 10*time.Second, func() bool {
		w.c.do("GET", "/api/v1/subtitles/activity", nil, &act)
		for _, a := range act["active"].([]any) {
			if strings.Contains(a.(map[string]any)["step"].(string), "Undertow · S02E03 · syncing en") {
				return true
			}
		}
		return false
	})
	close(w.syncer.gate)

	srt := strings.TrimSuffix(video, ".mkv") + ".en.srt"
	waitFor(t, "the English subtitle", 10*time.Second, func() bool { _, err := os.Stat(srt); return err == nil })
	b, _ := os.ReadFile(srt)
	cues, err := subtitles.ParseSRT(b)
	if err != nil || cues[0].Start != 2*time.Second-420*time.Millisecond || cues[0].Text != "Salt in the Wiring, line 1" {
		t.Fatalf("subtitle = %v %v (%q)", cues, err, b)
	}
	// The release-group match (score 85: group, source, resolution, title)
	// beat the more popular HDTV one; only one download counted.
	if w.os.Downloads() != 1 {
		t.Fatalf("downloads = %d", w.os.Downloads())
	}
	waitFor(t, "the subtitle recorded", 5*time.Second, func() bool {
		tr := findTrack(w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
		return tr != nil && tr["state"] == "have"
	})
	tr := track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
	if tr["sync"] != "synced" || tr["offsetMs"] != -420.0 || tr["score"] != 85.0 || tr["source"] != "download" ||
		!strings.Contains(tr["detail"].(string), "synced, offset −0.42 s") {
		t.Fatalf("track = %v", tr)
	}
	if fr := w.itemSubs(t, "series", id)["assignment"].(map[string]any); fr["source"] != "default" || fr["profile"].(map[string]any)["name"] != "English" {
		t.Fatalf("assignment = %v", fr)
	}
	waitFor(t, "the activity count", 5*time.Second, func() bool {
		w.c.do("GET", "/api/v1/subtitles/activity", nil, &act)
		return act["doneToday"] == 1.0 && len(act["active"].([]any)) == 0
	})
	// History says so, per episode.
	var hist []map[string]any
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(id)+"/history", nil, &hist), http.StatusOK)
	if hist[0]["event"] != "subtitle" || hist[0]["sourceTitle"] != saltRelease || hist[0]["data"].(map[string]any)["lang"] != "en" {
		t.Fatalf("history = %v", hist[0])
	}
	// The browser was told live.
	deadline := time.After(5 * time.Second)
	for got := false; !got; {
		select {
		case e := <-ev:
			got = e.Type == subtitles.EventDone && strings.Contains(string(e.Data), `"lang":"en"`)
		case <-deadline:
			t.Fatal("no subtitle.done event")
		}
	}
	// Item 64: the work files were never in the library folder, and only
	// the video and the finished sidecar are there now.
	w.syncer.mu.Lock()
	files := append([]string(nil), w.syncer.files...)
	w.syncer.mu.Unlock()
	for _, f := range files {
		if filepath.Dir(f) == filepath.Dir(video) {
			t.Fatalf("a work file was written beside the video: %s", f)
		}
	}
	ls, _ := os.ReadDir(filepath.Dir(video))
	names := []string{}
	for _, e := range ls {
		names = append(names, e.Name())
	}
	if strings.Join(names, " | ") != filepath.Base(srt)+" | "+filepath.Base(video) {
		t.Fatalf("the episode's folder holds %v", names)
	}
	// The provider got the app's User-Agent and the file's hash.
	for _, r := range w.os.Requests() {
		if r.Path == "/api/v1/subtitles" && (!strings.Contains(r.RawQuery, "moviehash=") || !strings.Contains(r.RawQuery, "parent_tmdb_id=91001")) {
			t.Fatalf("search = %s", r.RawQuery)
		}
		if !strings.HasPrefix(r.UserAgent, "StayArrwhile v") {
			t.Fatalf("user agent = %q", r.UserAgent)
		}
	}
}

// TestEmbeddedEnglishMeansNoDownload is checklist item 2: a file with an
// embedded English track already satisfies the profile.
func TestEmbeddedEnglishMeansNoDownload(t *testing.T) {
	w := newSubWorld(t, []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}},
		[]testfakes.OSSub{{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3}})
	t.Parallel()
	w.prober.tracks["Salt in the Wiring"] = []subtitles.Track{{Index: 2, Lang: "en", Codec: "subrip", Title: "English"}}

	id, video := w.importEpisode(t, "S02E03", "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv")
	waitFor(t, "the embedded track", 10*time.Second, func() bool {
		tr := findTrack(w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
		return tr != nil && tr["state"] == "have"
	})
	tr := track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
	if tr["source"] != "embedded" || tr["detail"] != "embedded track (subrip)" {
		t.Fatalf("track = %v", tr)
	}
	// Run the scheduled search as well: still nothing to fetch.
	job := w.runJob(t, subtitles.JobMissing)
	if w.os.Downloads() != 0 || w.syncer.calls != 0 {
		t.Fatalf("downloaded %d, synced %d (%v)", w.os.Downloads(), w.syncer.calls, job["message"])
	}
	for _, r := range w.os.Requests() {
		if r.Path == "/api/v1/subtitles" || r.Path == "/api/v1/download" {
			t.Fatalf("asked the provider: %s %s", r.Path, r.RawQuery)
		}
	}
	if _, err := os.Stat(strings.TrimSuffix(video, ".mkv") + ".en.srt"); err == nil {
		t.Fatal("a sidecar was written")
	}
	if w.prober.calls != 1 {
		t.Fatalf("probed %d times (once per file version)", w.prober.calls)
	}
}

// TestQuotaExhaustionIsAHealthWarning is checklist item 3: when the
// provider's download quota runs out, System health says so with the
// reset time, the subtitle waits, and a search is queued for after it.
func TestQuotaExhaustionIsAHealthWarning(t *testing.T) {
	w := newSubWorld(t, []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}},
		[]testfakes.OSSub{{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3}})
	t.Parallel()
	ev := w.events(t)
	w.os.SetUsed(20) // all 20 of today's downloads already used

	id, _ := w.importEpisode(t, "S02E03", "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv")
	var h map[string]any
	waitFor(t, "the quota warning", 10*time.Second, func() bool {
		h = healthItem(health(t, w.c), "subtitles-opensubtitles")
		return h != nil
	})
	reset := w.clock.Now().Add(24 * time.Hour).Truncate(time.Second).In(london(t)).Format("15:04")
	if h["tone"] != "warn" || h["title"] != "OpenSubtitles.com download quota used up" || h["state"] != "▲ Quota used until "+reset ||
		!strings.Contains(h["detail"].(string), "subtitle downloads resume at "+reset) || h["href"] != "/settings/connections" {
		t.Fatalf("health = %v (reset %s)", h, reset)
	}
	// The provider's quota is written when the download is refused; the
	// track's state only once the search has moved past that candidate, so
	// health can say it first (seen in a pre-flight, 2 Dec: "searching ·
	// fetching en"). Wait for the track to settle.
	var tr map[string]any
	waitFor(t, "the track to settle", 10*time.Second, func() bool {
		tr = track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
		return tr["state"] != "searching"
	})
	if tr["state"] != "wanted" || !strings.Contains(tr["detail"].(string), "download quota to reset") {
		t.Fatalf("track = %v", tr)
	}
	var prov []map[string]any
	expect(t, w.c.do("GET", "/api/v1/subtitles/providers", nil, &prov), http.StatusOK)
	if prov[0]["status"] != "quota" || prov[0]["quotaRemaining"] != 0.0 || prov[0]["quotaResetAt"].(float64) <= float64(w.clock.Now().UnixMilli()) {
		t.Fatalf("provider = %v", prov[0])
	}
	// A health event went out (the notifier routes it as a health warning).
	deadline := time.After(5 * time.Second)
	for got := false; !got; {
		select {
		case e := <-ev:
			got = e.Type == "health.changed" && strings.Contains(string(e.Data), "subtitle_quota")
		case <-deadline:
			t.Fatal("no health.changed event")
		}
	}
	// A search waits for just after the reset (queued just after the event
	// goes out).
	waitFor(t, "a search queued for after the reset", 5*time.Second, func() bool {
		var jobs []map[string]any
		expect(t, w.c.do("GET", "/api/v1/system/jobs?status=queued", nil, &jobs), http.StatusOK)
		for _, j := range jobs {
			if j["kind"] == subtitles.JobMissing {
				return true
			}
		}
		return false
	})
	// Manual download meanwhile: refused in plain words (429).
	expect(t, w.c.do("POST", "/api/v1/subtitles/download", map[string]any{"mediaFileId": 1, "candidate": map[string]any{
		"provider": "opensubtitles", "id": "302", "lang": "en", "release": saltRelease, "fileName": "", "hi": false, "forced": false,
		"hashMatch": false, "downloads": 0, "trusted": false, "machineTranslated": false, "uploaded": 0, "score": 0, "matched": []string{}}}, nil),
		http.StatusTooManyRequests)

	// After the reset the warning clears and the subtitle comes.
	w.clock.Set(w.clock.Now().Add(24*time.Hour + 2*time.Minute))
	if h := healthItem(health(t, w.c), "subtitles-opensubtitles"); h != nil {
		t.Fatalf("still warning after the reset: %v", h)
	}
	w.runJob(t, subtitles.JobMissing)
	if tr := track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "en"); tr["state"] != "have" {
		t.Fatalf("after the reset: %v", tr)
	}
}

// TestSyncFailureKeepsUnsyncedFile is checklist item 4: when alass fails,
// the unsynced file is placed anyway and the problem shows in Needs you;
// "Try the sync again" fixes it, "Find another" blocks it and fetches the
// next best.
func TestSyncFailureKeepsUnsyncedFile(t *testing.T) {
	w := newSubWorld(t, []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}},
		[]testfakes.OSSub{
			{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3},
			{FileID: 304, Language: "en", Release: "Undertow.S02E03.1080p.WEB-DL.H.264-OTHER", ParentTMDbID: 91001, Season: 2, Episode: 3},
		})
	t.Parallel()
	w.syncer.set(0, "alass couldn't sync it: error: no audio stream found in reference file")

	id, video := w.importEpisode(t, "S02E03", "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv")
	srt := strings.TrimSuffix(video, ".mkv") + ".en.srt"
	var act map[string]any
	waitFor(t, "the Needs-you card", 10*time.Second, func() bool {
		w.c.do("GET", "/api/v1/subtitles/activity", nil, &act)
		return len(act["problems"].([]any)) == 1
	})
	p := act["problems"].([]any)[0].(map[string]any)
	if p["itemTitle"] != "Undertow · S02E03" || p["lang"] != "en" || p["itemKind"] != "series" ||
		!strings.Contains(p["problem"].(string), "no audio stream found") {
		t.Fatalf("problem = %v", p)
	}
	// The unsynced file is in place, untouched.
	b, err := os.ReadFile(srt)
	if cues, _ := subtitles.ParseSRT(b); err != nil || cues[0].Start != 2*time.Second {
		t.Fatalf("unsynced file = %q %v", b, err)
	}
	tr := track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
	if tr["state"] != "failed" || tr["sync"] != "failed" || !strings.HasPrefix(tr["detail"].(string), "kept unsynced") {
		t.Fatalf("track = %v", tr)
	}
	if h := healthItem(health(t, w.c), "subtitles-problems"); h == nil || h["href"] != "/activity" {
		t.Fatalf("health = %v", h)
	}

	// Try the sync again: alass works now.
	w.syncer.set(800*time.Millisecond, "")
	expect(t, w.c.do("POST", "/api/v1/subtitles/files/"+jsonNum(p["id"].(float64))+"/resolve", map[string]any{"action": "retry_sync"}, nil), http.StatusAccepted)
	waitFor(t, "the resync", 10*time.Second, func() bool {
		tr := findTrack(w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
		return tr != nil && tr["state"] == "have"
	})
	b, _ = os.ReadFile(srt)
	if cues, _ := subtitles.ParseSRT(b); cues[0].Start != 2800*time.Millisecond {
		t.Fatalf("resynced = %v", cues[0])
	}
	w.c.do("GET", "/api/v1/subtitles/activity", nil, &act)
	if len(act["problems"].([]any)) != 0 {
		t.Fatalf("problems after the resync = %v", act["problems"])
	}
	// The unsynced copy went to the recycle bin, not deleted.
	recycled, _ := filepath.Glob(filepath.Join(w.media, ".recycle", "Undertow (2025)", "*.en.srt"))
	if len(recycled) != 1 {
		t.Fatalf("recycle bin = %v", recycled)
	}

	// Fail again with another file, then "Find another": that one is
	// blocked and the next best fetched.
	w.syncer.set(0, "alass took longer than 10m0s and was stopped")
	var mfid float64
	for _, f := range w.itemSubs(t, "series", id)["files"].([]any) {
		mfid = f.(map[string]any)["mediaFileId"].(float64)
	}
	var cands map[string]any
	expect(t, w.c.do("GET", "/api/v1/subtitles/candidates?mediaFileId="+jsonNum(mfid)+"&lang=en", nil, &cands), http.StatusOK)
	list := cands["candidates"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["id"] != "302" || list[0].(map[string]any)["score"] != 85.0 || cands["minScore"] != 40.0 {
		t.Fatalf("candidates = %v", cands)
	}
	// Pick the second one by hand: downloaded, its sync fails, kept unsynced.
	var picked map[string]any
	expect(t, w.c.do("POST", "/api/v1/subtitles/download", map[string]any{"mediaFileId": mfid, "candidate": list[1]}, &picked), http.StatusOK)
	if picked["state"] != "failed" || picked["release"] != "Undertow.S02E03.1080p.WEB-DL.H.264-OTHER" {
		t.Fatalf("picked = %v", picked)
	}
	w.syncer.set(0, "")
	expect(t, w.c.do("POST", "/api/v1/subtitles/files/"+jsonNum(picked["id"].(float64))+"/resolve", map[string]any{"action": "replace"}, nil), http.StatusAccepted)
	waitFor(t, "the replacement", 10*time.Second, func() bool {
		tr := findTrack(w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
		return tr != nil && tr["state"] == "have" && tr["sync"] == "synced"
	})
	if tr := track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "en"); tr["release"] != saltRelease {
		t.Fatalf("replacement = %v", tr)
	}
	// "Keep it unsynced" accepts a failed one: ● have, and Needs you is clear.
	w.syncer.set(0, "alass couldn't sync it: error: no audio stream found in reference file")
	expect(t, w.c.do("POST", "/api/v1/subtitles/download", map[string]any{"mediaFileId": mfid, "candidate": list[0]}, &picked), http.StatusOK)
	if picked["state"] != "failed" {
		t.Fatalf("picked = %v", picked)
	}
	expect(t, w.c.do("POST", "/api/v1/subtitles/files/"+jsonNum(picked["id"].(float64))+"/resolve", map[string]any{"action": "keep"}, nil), http.StatusAccepted)
	tr = track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
	if tr["state"] != "have" || !strings.Contains(tr["detail"].(string), "kept unsynced (your choice)") {
		t.Fatalf("kept = %v", tr)
	}
	w.c.do("GET", "/api/v1/subtitles/activity", nil, &act)
	if len(act["problems"].([]any)) != 0 {
		t.Fatalf("problems after keep = %v", act["problems"])
	}
}

// TestPerFileStatesAndUpgrade is checklist item 5's API: each file shows
// ● have / ○ wanted / ▲ failed per language; a better match replaces a
// weaker download within the upgrade window.
func TestPerFileStatesAndUpgrade(t *testing.T) {
	w := newSubWorld(t, []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}},
		[]testfakes.OSSub{{FileID: 301, Language: "en", Release: "Undertow.S02E03.720p.HDTV.x264-FGT", ParentTMDbID: 91001, Season: 2, Episode: 3}})
	t.Parallel()
	// English + Welsh, also forced: a profile on the HD-1080p quality profile.
	var prof map[string]any
	expect(t, w.c.do("POST", "/api/v1/subtitles/profiles", map[string]any{"name": "English + Welsh", "languages": []string{"en", "cy"},
		"forced": "no", "hearingImpaired": "avoid", "minScore": 10}, &prof), http.StatusCreated)
	expect(t, w.c.do("PUT", "/api/v1/subtitles/assignments", map[string]any{"targetKind": "quality_profile", "targetId": w.profiles["HD-1080p"],
		"mode": "profile", "profileId": prof["id"]}, nil), http.StatusNoContent)
	expect(t, w.c.do("POST", "/api/v1/subtitles/profiles", map[string]any{"name": "english + welsh", "languages": []string{"en"},
		"forced": "no", "hearingImpaired": "avoid", "minScore": 10}, nil), http.StatusCreated) // names differ by case only: allowed
	expect(t, w.c.do("POST", "/api/v1/subtitles/profiles", map[string]any{"name": "English + Welsh", "languages": []string{"en"},
		"forced": "no", "hearingImpaired": "avoid", "minScore": 10}, nil), http.StatusUnprocessableEntity)

	id, video := w.importEpisode(t, "S02E03", "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv")
	// A Welsh sidecar the owner put there counts as have.
	cy := strings.TrimSuffix(video, ".mkv") + ".cy.srt"
	if err := os.WriteFile(cy, []byte(testfakes.FakeSRT("Halen", 0)), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "English (title-only match, score 10)", 10*time.Second, func() bool {
		tr := findTrack(w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
		return tr != nil && tr["state"] == "have"
	})
	w.runJob(t, subtitles.JobMissing) // sees the Welsh sidecar
	item := w.itemSubs(t, "series", id)
	if item["assignment"].(map[string]any)["source"] != "quality" {
		t.Fatalf("assignment = %v", item["assignment"])
	}
	en, cyT := track(t, item, "Salt in the Wiring", "en"), track(t, item, "Salt in the Wiring", "cy")
	if en["score"] != 10.0 || cyT["state"] != "have" || cyT["source"] != "sidecar" {
		t.Fatalf("en = %v, cy = %v", en, cyT)
	}
	// Remove the Welsh file: ○ wanted (nothing found).
	_ = os.Remove(cy)
	w.runJob(t, subtitles.JobMissing)
	cyT = track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "cy")
	if cyT["state"] != "wanted" || !strings.Contains(cyT["detail"].(string), "No Welsh subtitle found yet") {
		t.Fatalf("cy = %v", cyT)
	}

	// A better English one appears (the release group's own). A day later
	// the scheduled search upgrades; the old one goes to the recycle bin.
	w.os.SetSubs(append(w.os.Subs, testfakes.OSSub{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3}))
	w.clock.Set(w.clock.Now().Add(25 * time.Hour))
	job := w.runJob(t, subtitles.JobMissing)
	en = track(t, w.itemSubs(t, "series", id), "Salt in the Wiring", "en")
	if en["score"] != 85.0 || en["release"] != saltRelease || !strings.Contains(job["message"].(string), "1 upgraded") {
		t.Fatalf("after the upgrade: %v (%v)", en, job["message"])
	}
	recycled, _ := filepath.Glob(filepath.Join(w.media, ".recycle", "Undertow (2025)", "*.en.srt"))
	if len(recycled) != 1 {
		t.Fatalf("recycle bin = %v", recycled)
	}
	// Per item: the series itself can opt out.
	expect(t, w.c.do("PUT", "/api/v1/subtitles/assignments", map[string]any{"targetKind": "series", "targetId": id, "mode": "none"}, nil), http.StatusNoContent)
	if a := w.itemSubs(t, "series", id)["assignment"].(map[string]any); a["source"] != "none" || a["mode"] != "none" {
		t.Fatalf("opted out = %v", a)
	}
	// Admin only.
	var member *client
	hw := &householdWorld{filmWorld: w.filmWorld}
	member, _ = hw.member(t, "sam", "member", "")
	expect(t, member.do("GET", "/api/v1/subtitles/items/series/"+jsonNum(id), nil, nil), http.StatusForbidden)
}
