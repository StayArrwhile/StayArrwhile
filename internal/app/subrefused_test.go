package app_test

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestRefusedSubtitleSearchStops is field notes item 68 (F13's kind of
// problem): OpenSubtitles answers one title's search with "Invalid
// domain". The first refusal is searched again on the next run; the same
// refusal twice in a row stops the scheduled searches for it, and one
// autopilot card says which call and host refused, the title, and the
// next step. Try again (once the cause is fixed) searches it at once.
func TestRefusedSubtitleSearchStops(t *testing.T) {
	t.Parallel()
	w := newSubWorld(t, []testfakes.Release{{Title: saltRelease, Size: 2300 << 20, Age: 30 * 24 * time.Hour, Seeders: 140, TVDbID: 401001}},
		[]testfakes.OSSub{{FileID: 302, Language: "en", Release: saltRelease, ParentTMDbID: 91001, Season: 2, Episode: 3, Count: 120,
			Content: testfakes.FakeSRT("Salt in the Wiring", 0)}})
	w.os.SetRefuse(func(r *http.Request) string {
		if strings.HasSuffix(r.URL.Path, "/subtitles") && strings.Contains(r.URL.RawQuery, "parent_tmdb_id=91001") {
			return "Invalid domain"
		}
		return ""
	})
	// The refused answer reaches the app a moment after the call shows in
	// the fake's log: hold it there, so the test must wait for the app, not
	// the fake (CI, 28 Nov 2026: the clock moved first, the hour's rest began
	// after the move, and the second run found the provider resting).
	w.os.SetAnswering(func(r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/subtitles") {
			time.Sleep(300 * time.Millisecond)
		}
	})
	searches := func() int {
		n := 0
		for _, r := range w.os.Requests() {
			if r.Path == "/api/v1/subtitles" {
				n++
			}
		}
		return n
	}
	file := "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv"
	_, video := w.importEpisode(t, "S02E03", file)
	// The refusal is noted, and the hour's rest starts, when the app has the
	// answer: wait for the import's subtitle search to finish, not for the
	// fake to see the call, before the clock moves (field notes item 82).
	waitFor(t, "the search after the import to finish", 10*time.Second, func() bool {
		var js []map[string]any
		w.c.do("GET", "/api/v1/system/jobs?limit=50", nil, &js)
		finished := false
		for _, j := range js {
			if j["kind"] == "subtitle_search" {
				if j["status"] != "done" {
					return false
				}
				finished = true
			}
		}
		return finished && searches() == 1
	})

	// The refusal rests a signed-in provider for an hour; then the next
	// scheduled run searches again and meets the same refusal.
	w.clock.Advance(61 * time.Minute)
	runJob(t, w.c, "subtitle_missing")
	if searches() != 2 {
		t.Fatalf("searches = %d after the second run, want 2", searches())
	}
	var cards struct {
		Cards []struct {
			Key, Title, Detail, NextStep string
			Tried                        []string
		}
	}
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cards), http.StatusOK)
	host := strings.TrimPrefix(w.os.URL, "http://")
	if len(cards.Cards) != 1 || cards.Cards[0].Key != "subtitles:refused" ||
		!strings.Contains(cards.Cards[0].Detail, "OpenSubtitles refused the API key (Invalid domain) on the search at "+host) ||
		len(cards.Cards[0].Tried) != 1 || !strings.HasPrefix(cards.Cards[0].Tried[0], "Undertow · S02E03 · English") {
		t.Fatalf("cards = %+v", cards.Cards)
	}
	// Stopped: later runs leave it alone.
	w.clock.Advance(7 * time.Hour)
	runJob(t, w.c, "subtitle_missing")
	if searches() != 2 {
		t.Fatalf("searches = %d after a stopped title's run, want still 2", searches())
	}

	// The owner fixes the key; Try again searches it now.
	w.os.SetRefuse(nil)
	var cs struct {
		Cards []struct{ ID int64 }
	}
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	expect(t, w.c.do("POST", "/api/v1/autopilot/cards/"+jsonNum(float64(cs.Cards[0].ID))+"/resolve", map[string]string{"action": "retry"}, nil), http.StatusAccepted)
	srt := strings.TrimSuffix(video, ".mkv") + ".en.srt"
	waitFor(t, "the English subtitle", 15*time.Second, func() bool { _, err := os.Stat(srt); return err == nil })
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	if len(cs.Cards) != 0 {
		t.Fatalf("cards left: %+v", cs.Cards)
	}
}
