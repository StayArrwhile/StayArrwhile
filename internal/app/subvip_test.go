package app_test

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestVIPAccountKeepsSearching is field notes item 90. The owner's VIP
// account signs in and gets its own API host, which refuses every call
// without the sign-in token ("Invalid domain"). v0.4.0 sent searches there
// without the token: Test turned the card green and the next search was
// refused, then the provider rested and the hour's retry reused the same
// client, and the missing-subtitle run counted 100 "searches" with nothing
// searched. Now searches carry the token; a run while the provider rests
// searches nothing and says why; the retry after the rest signs in afresh.
func TestVIPAccountKeepsSearching(t *testing.T) {
	t.Parallel()
	w := newSubWorld(t, []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}},
		[]testfakes.OSSub{{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3, Count: 120,
			Content: testfakes.FakeSRT("Salt in the Wiring", 0)}})
	vip := strings.Replace(strings.TrimPrefix(w.os.URL, "http://"), "127.0.0.1", "localhost", 1)
	w.os.SetLoginBaseURL(vip)
	var prov map[string]any
	expect(t, w.c.do("POST", "/api/v1/subtitles/providers/opensubtitles/test", nil, &prov), http.StatusOK)
	if prov["status"] != "ok" {
		t.Fatalf("Test with the VIP account: %v", prov)
	}
	count := func(path string) (n int) {
		for _, r := range w.os.Requests() {
			if r.Path == "/api/v1"+path {
				n++
			}
		}
		return n
	}

	// The search after the import goes to the VIP host with the token, and
	// the subtitle arrives.
	file := "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv"
	_, video := w.importEpisode(t, "S02E03", file)
	srt := strings.TrimSuffix(video, ".mkv") + ".en.srt"
	waitFor(t, "the English subtitle", 15*time.Second, func() bool { _, err := os.Stat(srt); return err == nil })
	for _, r := range w.os.Requests() {
		if r.Path == "/api/v1/subtitles" && (!strings.HasPrefix(r.Host, "localhost:") || !r.Auth) {
			t.Errorf("search sent to %s, token %v (want the VIP host with the token)", r.Host, r.Auth)
		}
	}
	prov = w.osProvider(t)
	if prov["status"] != "ok" {
		t.Errorf("card after the search: %v · %v", prov["status"], prov["lastError"])
	}

	// OpenSubtitles refuses every search (both hosts): the provider rests.
	waitFor(t, "the import's subtitle search to finish", 10*time.Second, func() bool {
		var js []map[string]any
		w.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &js)
		for _, j := range js {
			if j["kind"] == "subtitle_search" && j["status"] != "done" {
				return false
			}
		}
		return true
	})
	w.os.SetRefuse(func(r *http.Request) string {
		if strings.HasSuffix(r.URL.Path, "/subtitles") {
			return "Invalid domain"
		}
		return ""
	})
	if err := os.Remove(srt); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(25 * time.Hour) // the file is due again
	runJob(t, w.c, "subtitle_missing")
	prov = w.osProvider(t)
	if prov["status"] != "login" || !strings.Contains(prov["lastError"].(string), "Invalid domain") {
		t.Fatalf("card after the refusal: %v · %v", prov["status"], prov["lastError"])
	}

	// Within the hour: nothing searched, nothing counted, and the summary
	// says why.
	searches := count("/subtitles")
	w.clock.Advance(10 * time.Minute)
	job := runJob(t, w.c, "subtitle_missing")
	if n := count("/subtitles"); n != searches {
		t.Errorf("%d searches while the provider rests", n-searches)
	}
	msg, _ := job["message"].(string)
	if !strings.Contains(msg, "nothing searched: OpenSubtitles.com is resting after a refused sign-in until") || strings.Contains(msg, "stopped after 100") {
		t.Errorf("summary while resting: %q", msg)
	}

	// After the hour, with the refusal gone: a fresh sign-in, the search,
	// the subtitle, and the card back to OK.
	w.os.SetRefuse(nil)
	logins := count("/login")
	w.clock.Advance(61 * time.Minute)
	runJob(t, w.c, "subtitle_missing")
	if count("/login") == logins {
		t.Errorf("the retry after the rest reused the old sign-in")
	}
	waitFor(t, "the English subtitle again", 15*time.Second, func() bool { _, err := os.Stat(srt); return err == nil })
	prov = w.osProvider(t)
	if prov["status"] != "ok" {
		t.Errorf("card after the retry: %v · %v", prov["status"], prov["lastError"])
	}
}

// osProvider is the OpenSubtitles card from the providers list.
func (w *subWorld) osProvider(t *testing.T) map[string]any {
	t.Helper()
	var list []map[string]any
	expect(t, w.c.do("GET", "/api/v1/subtitles/providers", nil, &list), http.StatusOK)
	for _, p := range list {
		if p["name"] == "opensubtitles" {
			return p
		}
	}
	t.Fatalf("no OpenSubtitles in %v", list)
	return nil
}
