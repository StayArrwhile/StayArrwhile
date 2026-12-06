package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The size an indexer's page gives can be wrong: 1337x's "44.4 GB" was read
// as 44 bytes, and a profile that turns down anything over 10 GB grabbed
// 44 GB releases that then replaced good files. Nothing looked at the size
// again once it was known. Now, as soon as the download client says how big
// a download really is, the release is judged again at that size, and one
// the profile turns down is stopped before it downloads (#184).

// sizeLiar is a Bluray-1080p release whose indexer page says 8 GiB while
// its torrent holds 44.4 GB, with more seeders than the honest one so it is
// grabbed first.
var sizeLiar = testfakes.Release{Title: "Northlight.2024.1080p.BluRay.x264-BIGLIE", Size: 8 << 30, Age: 48 * time.Hour, Seeders: 900, TMDbID: 812001,
	Files: []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.BluRay.x264-BIGLIE.mkv", Size: 44_400_000_000}}}

// sizeHonest says 9 GiB and holds a small file: its real size is another
// than the page's too, and fits.
var sizeHonest = testfakes.Release{Title: "Northlight.2024.1080p.BluRay.x264-SPARKS", Size: 9 << 30, Age: 40 * time.Hour, Seeders: 50, TMDbID: 812001}

type sizeCards struct {
	Cards []struct {
		ID         int64
		Area       string
		Title      string
		Detail     string
		DownloadID int64
		Choices    []struct{ Action string }
	}
}

type sizeLog struct {
	Entries []struct{ Area, Action, Outcome, Title, Reason, Detail string }
}

// setSizeMode sets Settings · Autopilot's "Sizes the indexer got wrong".
func setSizeMode(t *testing.T, w *filmWorld, mode string) {
	t.Helper()
	var st map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &st), http.StatusOK)
	if sz, _ := st["size"].(map[string]any); sz == nil || sz["mode"] != "auto" {
		t.Fatalf("size check settings = %v, want Automatic by default", st["size"])
	}
	st["size"] = map[string]any{"mode": mode}
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", st, &st), http.StatusOK)
	if st["size"].(map[string]any)["mode"] != mode {
		t.Fatalf("saved %v", st["size"])
	}
}

func addSpaceSaverFilm(t *testing.T, w *filmWorld) string {
	t.Helper()
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": true}, &film), http.StatusCreated)
	return jsonNum(film["id"].(float64))
}

// TestADownloadItsProfileRefusesAtItsRealSizeIsRemoved: Automatic, the
// default. The 44.4 GB release is removed from qBittorrent with its data
// before it finishes, blocklisted on every indexer and searched again; the
// honest release is grabbed and imported. The log, the blocklist and the
// film's history say why, in words.
func TestADownloadItsProfileRefusesAtItsRealSizeIsRemoved(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar, sizeHonest}, nil)
	id := addSpaceSaverFilm(t, w)
	var film map[string]any
	waitFor(t, "the honest release on disk", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	if added := w.qbit.Added(); !slices.Equal(added, []string{sizeLiar.Title, sizeHonest.Title}) {
		t.Fatalf("added %v, want the liar, then the honest one", added)
	}
	if len(removedWithData(w.qbit)) != 1 {
		t.Fatalf("removed with data = %v, want the 44.4 GB download", removedWithData(w.qbit))
	}
	var imported string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT title FROM downloads WHERE status = 'imported'`).Scan(&imported)
	if imported != sizeHonest.Title {
		t.Fatalf("imported %q, want the honest release", imported)
	}
	var bl []map[string]any
	expect(t, w.c.do("GET", "/api/v1/blocklist", nil, &bl), http.StatusOK)
	if len(bl) != 1 || bl[0]["sourceTitle"] != sizeLiar.Title ||
		!strings.Contains(fmt.Sprint(bl[0]["reason"]), "44.4 GB, not the 8.6 GB the indexer showed") {
		t.Fatalf("blocklist = %v", bl)
	}
	var log sizeLog
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	if len(log.Entries) != 1 || log.Entries[0].Action != "refused" || log.Entries[0].Title != "Northlight (2024)" ||
		!strings.Contains(log.Entries[0].Reason, "your profile HD Space Saver refuses it") ||
		!strings.Contains(log.Entries[0].Reason, "Size: over 10 GB") {
		t.Fatalf("autopilot log = %+v", log.Entries)
	}
	var hist []map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/history", nil, &hist), http.StatusOK)
	refused := false
	for _, h := range hist {
		refused = refused || (h["event"] == "failed" && h["data"].(map[string]any)["refused"] == "size")
	}
	if !refused {
		t.Fatalf("history = %v, want the refusal", hist)
	}
	// The honest release's real size was judged too, and kept with it.
	var size, score int64
	var rel string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT size, cf_score, release_json FROM downloads WHERE title = ?`, sizeHonest.Title).Scan(&size, &score, &rel)
	if size != 2<<20 || !strings.Contains(rel, fmt.Sprintf(`"size":%d`, 2<<20)) || score != 0 {
		t.Fatalf("honest download: size %d, score %d, release %s", size, score, rel)
	}
}

// TestAskMeStopsADownloadAtItsRealSize: Ask me pauses it and asks in Needs
// you; Remove and search again removes it as Automatic does.
func TestAskMeStopsADownloadAtItsRealSize(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar, sizeHonest}, nil)
	setSizeMode(t, w, "ask")
	id := addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	if !slices.Equal(w.qbit.Paused(), []string{sizeLiar.Title}) {
		t.Fatalf("paused %v, want the 44.4 GB download", w.qbit.Paused())
	}
	if card.Title != "Northlight (2024) is 44.4 GB, not the 8.6 GB the indexer showed" ||
		!strings.Contains(card.Detail, "Your profile HD Space Saver refuses it at that size") || !strings.Contains(card.Detail, "paused") {
		t.Fatalf("card = %+v", card)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/autopilot/cards/%d/resolve", card.ID), map[string]string{"action": "remove"}, nil), http.StatusAccepted)
	var film map[string]any
	waitFor(t, "the honest release on disk", 20*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	if len(removedWithData(w.qbit)) != 1 {
		t.Fatalf("removed with data = %v", removedWithData(w.qbit))
	}
	var bl []map[string]any
	expect(t, w.c.do("GET", "/api/v1/blocklist", nil, &bl), http.StatusOK)
	if len(bl) != 1 || bl[0]["sourceTitle"] != sizeLiar.Title || !strings.Contains(fmt.Sprint(bl[0]["reason"]), "by you, 44.4 GB") {
		t.Fatalf("blocklist = %v", bl)
	}
	var cs sizeCards
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	if len(cs.Cards) != 0 {
		t.Fatalf("cards left: %+v", cs.Cards)
	}
}

// TestKeepDownloadingResumesIt: Keep downloading resumes the download, and
// it isn't asked about again, here or at its import.
func TestKeepDownloadingResumesIt(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "ask")
	addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/autopilot/cards/%d/resolve", card.ID), map[string]string{"action": "keep"}, nil), http.StatusAccepted)
	if len(w.qbit.Paused()) != 0 {
		t.Fatalf("still paused: %v", w.qbit.Paused())
	}
	calls := w.qbit.InfoCalls()
	waitFor(t, "three more polls", 10*time.Second, func() bool { return w.qbit.InfoCalls() >= calls+3 })
	var cs sizeCards
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	if len(cs.Cards) != 0 || len(w.qbit.Paused()) != 0 || len(removedWithData(w.qbit)) != 0 {
		t.Fatalf("asked again: cards %+v, paused %v, removed %v", cs.Cards, w.qbit.Paused(), removedWithData(w.qbit))
	}
	var log sizeLog
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	if len(log.Entries) != 2 || log.Entries[0].Action != "kept" || log.Entries[1].Action != "asked" {
		t.Fatalf("autopilot log = %+v", log.Entries)
	}
	// The choice is kept with the release, as a refusal the owner took it
	// with at its real size and score: what the import goes by
	// (decision.OwnerAccepted), so it doesn't ask again.
	var rel string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT release_json FROM downloads WHERE title = ?`, sizeLiar.Title).Scan(&rel)
	var kept decision.Decision
	if err := json.Unmarshal([]byte(rel), &kept); err != nil {
		t.Fatal(err)
	}
	accepted := false
	for _, r := range kept.Rejections {
		accepted = accepted || (r.Code == decision.CodeScoreBelowMin && strings.HasPrefix(r.Message, "Kept by you at its real size: "))
	}
	if !accepted || kept.Candidate.Size != 44_400_000_000 || kept.Score != -10000 ||
		!decision.OwnerAccepted(kept, decision.Misfit{Code: decision.CodeScoreBelowMin}, 44_400_000_000, -10000, kept.Formats) {
		t.Fatalf("kept release: size %d, score %d, rejections %+v", kept.Candidate.Size, kept.Score, kept.Rejections)
	}
	// Its import goes by the choice: in, not held as a copy that doesn't fit.
	if st, blocked := downloadOutcome(t, w, sizeLiar.Title); st != "imported" {
		t.Fatalf("kept, then the import was %s: %s", st, blocked)
	}
}

// downloadOutcome waits for a download to be imported, held or failed, and
// says which, with what held it.
func downloadOutcome(t *testing.T, w *filmWorld, title string) (status, blocked string) {
	t.Helper()
	waitFor(t, "the download's outcome", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, blocked_json FROM downloads WHERE title = ?`, title).Scan(&status, &blocked)
		return status == "imported" || status == "blocked" || status == "failed"
	})
	return status, blocked
}

// TestOffLeavesItToTheImport: Off stops nothing while it downloads; the
// import guard holds it.
func TestOffLeavesItToTheImport(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "off")
	addSpaceSaverFilm(t, w)
	if st, blocked := downloadOutcome(t, w, sizeLiar.Title); st != "blocked" || !strings.Contains(blocked, `"code":"doesnt_fit"`) {
		t.Fatalf("with the size check off, the import was %s: %s", st, blocked)
	}
	var cs sizeCards
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs), http.StatusOK)
	if len(cs.Cards) != 0 || len(w.qbit.Paused()) != 0 || len(removedWithData(w.qbit)) != 0 {
		t.Fatalf("Off stopped it: cards %+v, paused %v, removed %v", cs.Cards, w.qbit.Paused(), removedWithData(w.qbit))
	}
}

// TestAGrabByHandOverASizeRefusalCoversThatSize: the owner grabs by hand a
// release the engine turned down at 50 GB, over Bluray-1080p's 47.0 GB for
// the film. As big as the page said (within 5%), it goes in, as they chose.
// One that turns out 60 GB is more than they chose: it is stopped while it
// downloads (paused and asked about: a release the owner took over a
// refusal is never removed by itself), and with the size check off the
// import holds it.
func TestAGrabByHandOverASizeRefusalCoversThatSize(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, mode, want string
		real             int64
	}{
		{"as big as the page said", "auto", "imported", 51_000_000_000},
		{"bigger: stopped while it downloads, and asked about", "auto", "asked", 60_000_000_000},
		{"bigger, with the size check off: held at the import", "off", "blocked", 60_000_000_000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			title := "Northlight.2024.1080p.BluRay.x264-HUGE"
			w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 50_000_000_000, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
				Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: tc.real}}}}, nil)
			if tc.mode != "auto" {
				setSizeMode(t, w, tc.mode)
			}
			var film map[string]any
			expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
			id := jsonNum(film["id"].(float64))
			var res struct {
				Decisions []struct{ Rejections []struct{ Code string } }
			}
			expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
			if len(res.Decisions) != 1 || len(res.Decisions[0].Rejections) != 1 || res.Decisions[0].Rejections[0].Code != "size_too_large" {
				t.Fatalf("decisions = %+v, want the release refused as too large", res.Decisions)
			}
			expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, nil), http.StatusCreated)
			if tc.want == "asked" {
				waitSizeCard(t, w)
				if len(removedWithData(w.qbit)) != 0 || !slices.Equal(w.qbit.Paused(), []string{title}) {
					t.Fatalf("removed %v, paused %v", removedWithData(w.qbit), w.qbit.Paused())
				}
				return
			}
			st, blocked := downloadOutcome(t, w, title)
			if st != tc.want || (st == "blocked" && !strings.Contains(blocked, `"code":"doesnt_fit"`)) {
				t.Fatalf("%s: the download was %s (%s), want %s", tc.name, st, blocked, tc.want)
			}
		})
	}
}

func waitSizeCard(t *testing.T, w *filmWorld) (card struct {
	ID         int64
	Area       string
	Title      string
	Detail     string
	DownloadID int64
	Choices    []struct{ Action string }
}) {
	t.Helper()
	waitFor(t, "the size card", 20*time.Second, func() bool {
		var cs sizeCards
		w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs)
		for _, c := range cs.Cards {
			if c.Area == "size" {
				card = c
				return true
			}
		}
		return false
	})
	return card
}

// TestASeasonPackIsJudgedPerEpisode: a pack's real size is divided among
// its episodes, each held to one episode's limit. The page says 12 GiB for
// six episodes; the files are 10 GiB each, over Bluray-1080p's 8.5 GB for
// a 52-minute episode. A single episode is held to the same limit.
func TestASeasonPackIsJudgedPerEpisode(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		release testfakes.Release
	}{
		{"pack", testfakes.Release{Title: "Undertow.S01.1080p.BluRay.x264-BIGLIE", Size: 12 << 30, Age: 200 * time.Hour, Seeders: 50, TVDbID: 401001,
			Files: episodeFiles(1, 6, 10<<30)}},
		{"episode", testfakes.Release{Title: "Undertow.S01E01.1080p.BluRay.x264-BIGLIE", Size: 2 << 30, Age: 200 * time.Hour, Seeders: 50, TVDbID: 401001,
			Files: episodeFiles(1, 1, 10<<30)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newSeriesWorld(t, []testfakes.Release{tc.release})
			monitor := "all"
			if tc.name == "episode" {
				monitor = "none"
			}
			sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": monitor, "profileId": w.profiles["Any"]})
			if tc.name == "episode" {
				e1 := w.episodes(t, sr["id"].(float64))["S01E01"]
				expect(t, w.c.do("PUT", "/api/v1/episodes/"+jsonNum(e1["id"].(float64)), map[string]any{"monitored": true}, nil), http.StatusOK)
			}
			w.runJob(t, "missing_search")
			// The log is written once the client has removed it: wait for the
			// log line itself, not the removal.
			var log sizeLog
			waitFor(t, "the refusal in the log", 20*time.Second, func() bool {
				w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log)
				return len(log.Entries) > 0
			})
			if len(removedWithData(w.qbit)) != 1 || len(log.Entries) != 1 || log.Entries[0].Action != "refused" || log.Entries[0].Title != "Undertow" ||
				!strings.Contains(log.Entries[0].Reason, "over the 8.5 GB limit for Bluray-1080p on") {
				t.Fatalf("autopilot log = %+v", log.Entries)
			}
		})
	}
}

func episodeFiles(season, n int, size int64) []testfakes.TorrentFile {
	var out []testfakes.TorrentFile
	for ep := 1; ep <= n; ep++ {
		out = append(out, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S%02dE%02d.1080p.BluRay.x264-BIGLIE.mkv", season, ep), Size: size})
	}
	return out
}

// TestASizeCardGoesWithItsDownload: a card asking about a download closes
// once the download is removed another way, even with nothing else in the
// queue to poll.
func TestASizeCardGoesWithItsDownload(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{sizeLiar}, nil)
	setSizeMode(t, w, "ask")
	addSpaceSaverFilm(t, w)
	card := waitSizeCard(t, w)
	expect(t, w.c.do("DELETE", fmt.Sprintf("/api/v1/queue/%d", card.DownloadID), nil, nil), http.StatusNoContent)
	waitFor(t, "the card to close", 10*time.Second, func() bool {
		var cs sizeCards
		w.c.do("GET", "/api/v1/autopilot/cards", nil, &cs)
		return len(cs.Cards) == 0
	})
}

// removedWithData is what the fake qBittorrent removed with its data, read
// under its lock: it writes the list while it serves the poll.
func removedWithData(q *testfakes.QBit) (out []string) {
	q.Configure(func(q *testfakes.QBit) { out = append(out, q.RemovedWithData...) })
	return out
}
