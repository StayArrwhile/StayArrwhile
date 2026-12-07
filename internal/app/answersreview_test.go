package app_test

// A person's answer on an import's card, against what the v0.4.5 release
// review found it got wrong: each test failed before its fix. An answer
// belongs to the download: every later try of its import has it, and it
// settles its own card's check and nothing else.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// cardOf reads a held download's card.
func cardOf(t *testing.T, w *filmWorld, dl int64) (code string, answered []string, raw string) {
	t.Helper()
	_ = w.h.app.DB.SQL.QueryRow(`SELECT blocked_json FROM downloads WHERE id = ?`, dl).Scan(&raw)
	var b struct {
		Code     string
		Answered []string
	}
	_ = json.Unmarshal([]byte(raw), &b)
	return b.Code, b.Answered, raw
}

// answer presses a card's button and waits for the import it queued.
func answer(t *testing.T, w *filmWorld, dl int64, action string) (status, code string) {
	t.Helper()
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": action}, nil), http.StatusAccepted)
	importDecided(t, w, dl, "the import tried after "+action)
	_ = w.h.app.DB.SQL.QueryRow(`SELECT status FROM downloads WHERE id = ?`, dl).Scan(&status)
	code, _, _ = cardOf(t, w, dl)
	return status, code
}

// importDecided waits until no import is queued or running and the
// download is held or in.
func importDecided(t *testing.T, w *filmWorld, dl int64, what string) {
	t.Helper()
	waitFor(t, what, 30*time.Second, func() bool {
		var status string
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status FROM downloads WHERE id = ?`, dl).Scan(&status)
		_ = w.h.app.DB.SQL.QueryRow(`SELECT COUNT(*) FROM jobs WHERE kind = 'import' AND status IN ('queued', 'running')`).Scan(&n)
		return n == 0 && (status == "blocked" || status == "imported")
	})
}

// noBin makes the recycle bin, and the fallback beside the library,
// impossible to create: their paths are files.
func noBin(t *testing.T, w *filmWorld) {
	t.Helper()
	for _, name := range []string{".recycle", "_recycle"} {
		_ = os.RemoveAll(filepath.Join(w.media, name))
		if err := os.WriteFile(filepath.Join(w.media, name), []byte("not a folder"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// heldUpgrade is a film whose 720p file an upgrade search replaces with a
// 1080p listed at 8 GiB whose file is 42 GiB, which HD Space Saver's "Size:
// over 10 GB" holds as doesn't fit; the recycle bin can't be made.
func heldUpgrade(t *testing.T) (w *filmWorld, id, dl int64, first string) {
	t.Helper()
	first, big := "Northlight.2024.720p.BluRay.x264-AAA", "Northlight.2024.1080p.BluRay.x264-GRP"
	w = newFilmWorld(t, []testfakes.Release{
		sized(first, 4<<30, 812001),
		{Title: big, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
			Files: []testfakes.TorrentFile{{Path: big + ".mkv", Size: 42 << 30}}},
	}, nil)
	setSizeMode(t, w, "off") // the import's guard is what this is about
	w.torznab.Hide(map[int]bool{1: true})
	id = addWithFile(t, w, 812001, "HD Space Saver")
	noBin(t, w)
	w.torznab.Hide(nil)
	runJob(t, w.c, "upgrade_search")
	var status, code string
	waitFor(t, "the upgrade held", 30*time.Second, func() bool {
		dl, status, code = heldCard(t, w, big)
		return status == "blocked"
	})
	if code != "doesnt_fit" {
		t.Fatalf("setup: the upgrade is held as %q, want doesnt_fit", code)
	}
	return w, id, dl, first
}

// Import anyway on the doesn't-fit card, then the recycle bin can't be
// made: "Replace without keeping the old file" ran without the first
// answer, so the doesn't-fit card came back, and Import anyway again ran
// without the second, so the recycle card came back: for ever.
func TestReplaceWithoutKeepingAfterImportAnywayImports(t *testing.T) {
	t.Parallel()
	w, id, dl, first := heldUpgrade(t)
	if status, code := answer(t, w, dl, "import_anyway"); status != "blocked" || code != "recycle_failed" {
		t.Fatalf("setup: after Import anyway the download is %s %q, want held as recycle_failed", status, code)
	}
	status, code := answer(t, w, dl, "replace_delete")
	if status != "imported" {
		_, answered, raw := cardOf(t, w, dl)
		again, _ := answer(t, w, dl, "import_anyway")
		file, _ := fileFitOf(t, w, id)
		t.Fatalf("Replace without keeping the old file, after Import anyway: held again as %q (answered %v: %s); Import anyway then: %s; the film's file is still %v",
			code, answered, raw, again, file["sceneName"])
	}
	if file, _ := fileFitOf(t, w, id); file["sceneName"] == first {
		t.Fatalf("imported, but the film's file is still %v", file["sceneName"])
	}
}

// The same, with the upgrade grabbed by hand (Any's cutoff raised): the
// recycle card's way out undid the answer before it.
func TestReplaceWithoutKeepingKeepsAnEarlierImportAnyway(t *testing.T) {
	t.Parallel()
	first, second := "Northlight.2024.1080p.BluRay.x264-SPARKS", "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"
	w := newFilmWorld(t, []testfakes.Release{
		{Title: first, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: second, Size: 9 << 30, Age: 48 * time.Hour, Seeders: 60, TMDbID: 812001,
			Files: []testfakes.TorrentFile{{Path: second + ".mkv", Size: 42 << 30}}},
	}, nil)
	setSizeMode(t, w, "off")
	// Held imports wait for a person: the autopilot neither names another
	// bin nor tries again by itself.
	var st map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &st), http.StatusOK)
	imp, _ := st["imports"].(map[string]any)
	imp["mode"] = "ask"
	st["imports"] = imp
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", st, nil), http.StatusOK)
	upgradeToRemux(t, w)
	sizeFormatScore(t, w, "Any", -10000)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	grab(t, w, id, 0)
	old := filepath.Join(w.media, "films", "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	waitFor(t, "the first import", 20*time.Second, func() bool { _, err := os.Stat(old); return err == nil })
	bin := filepath.Join(w.media, ".recycle")
	if err := os.RemoveAll(bin); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bin, []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	grab(t, w, id, 1)
	var dl int64
	var status, code string
	waitFor(t, "the upgrade held", 30*time.Second, func() bool {
		dl, status, code = heldCard(t, w, second)
		return status == "blocked" || status == "imported"
	})
	if status != "blocked" || code != "doesnt_fit" {
		t.Fatalf("setup: wanted the doesn't-fit card first, got %s %s", status, code)
	}
	if status, code = answer(t, w, dl, "import_anyway"); status != "blocked" || code != "recycle_failed" {
		t.Fatalf("setup: wanted the recycle card after Import anyway, got %s %s", status, code)
	}
	if status, code = answer(t, w, dl, "replace_delete"); status != "imported" {
		_, _, raw := cardOf(t, w, dl)
		t.Fatalf("Replace without keeping the old file, after Import anyway: held again as %q: %s", code, raw)
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("the old file is still there, though the owner said to replace it without keeping it")
	}
}

// The autopilot's own retry of a held import (and an import queued again
// after a restart) carries no answers of its own: the doesn't-fit card came
// back after Import anyway, its answer gone.
func TestAnAnswerOutlivesTheAutopilotsRetry(t *testing.T) {
	t.Parallel()
	w, _, dl, _ := heldUpgrade(t)
	if status, code := answer(t, w, dl, "import_anyway"); status != "blocked" || code != "recycle_failed" {
		t.Fatalf("setup: after Import anyway the download is %s %q, want held as recycle_failed", status, code)
	}
	// What the autopilot's retry does (app.retryImport): back in the queue,
	// and an import with nothing but the download.
	ctx := context.Background()
	if ok, err := w.h.app.Downloads.RetryImport(ctx, dl, ""); err != nil || !ok {
		t.Fatalf("retry: %v %v", ok, err)
	}
	if _, _, err := w.h.app.Jobs.Enqueue(ctx, "import", map[string]any{"downloadId": dl}, jobs.EnqueueOptions{Trigger: jobs.TriggerSystem, Priority: 5}); err != nil {
		t.Fatal(err)
	}
	importDecided(t, w, dl, "the autopilot's try")
	if code, answered, raw := cardOf(t, w, dl); code != "recycle_failed" {
		t.Fatalf("after the autopilot's try the card is %q, answered %v (%s): the owner's Import anyway was lost", code, answered, raw)
	}
}

// A season pack is on its way; S01E01 gets a file of its own meanwhile
// (grabbed by hand). The pack's files turn out not to fit (listed at 6 GiB,
// 21 GiB each): the first import leaves S01E01 out as not an upgrade and
// holds the rest as doesn't fit. Import anyway on that card, which never
// named S01E01, replaced S01E01's better file too.
func TestImportAnywayOnAPackLeavesAnEpisodeItsCardNeverNamed(t *testing.T) {
	t.Parallel()
	liarPack, single := "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-NTb", "Undertow.S01E01.1080p.WEB-DL.DDP5.1.H.264-GRP"
	var files []testfakes.TorrentFile
	for n := 1; n <= 6; n++ {
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-NTb.mkv", n), Size: 21 << 30})
	}
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: liarPack, Size: 6 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files},
		{Title: single, Size: 1 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001,
			Files: []testfakes.TorrentFile{{Path: single + ".mkv", Size: 1 << 30}}},
	})
	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	ap["size"].(map[string]any)["mode"] = "off"
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", ap, nil), http.StatusOK)
	w.torznab.Hide(map[int]bool{1: true})
	w.qbit.Stick(liarPack, testfakes.Stuck{State: "downloading", Seeds: 9, Speed: 1 << 20})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["TV HD-1080p"], "search": true})
	id := sr["id"].(float64)
	waitFor(t, "the pack on its way", 30*time.Second, func() bool {
		_, status, _ := heldCard(t, w.filmWorld, liarPack)
		return status == "downloading" || status == "queued"
	})
	// The owner grabs S01E01 by hand while the pack downloads.
	w.torznab.Hide(map[int]bool{0: true})
	e1 := w.episodes(t, id)["S01E01"]
	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/series/%s/releases?season=1&episodeId=%s", jsonNum(id), jsonNum(e1["id"].(float64))), nil, &rs), http.StatusOK)
	guid, idx := "", 0
	for _, d := range rs.Decisions {
		if d.Candidate.Title == single {
			guid, idx = d.Candidate.GUID, d.Candidate.IndexerID
		}
	}
	if guid == "" {
		t.Fatalf("setup: the manual search doesn't list %s: %+v", single, rs.Decisions)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/series/%s/releases/grab", jsonNum(id)), map[string]any{"guid": guid, "indexerId": idx}, nil), http.StatusCreated)
	waitFor(t, "S01E01's own file", 30*time.Second, func() bool {
		return w.episodes(t, id)["S01E01"]["state"] == "ondisk"
	})
	if f, _ := w.episodes(t, id)["S01E01"]["file"].(map[string]any); f == nil || f["size"].(float64) != 1<<30 {
		t.Fatalf("setup: S01E01's file: %v", f)
	}
	w.torznab.Hide(nil)
	w.qbit.Unstick(liarPack)
	var dl int64
	var code string
	waitFor(t, "the pack held", 30*time.Second, func() bool {
		var status string
		dl, status, code = heldCard(t, w.filmWorld, liarPack)
		return status == "blocked"
	})
	var card struct{ Detail string }
	_, _, raw := cardOf(t, w.filmWorld, dl)
	_ = json.Unmarshal([]byte(raw), &card)
	if code != "doesnt_fit" || strings.Contains(card.Detail, "S01E01") {
		t.Fatalf("setup: held as %q: %s", code, card.Detail)
	}
	if f, _ := w.episodes(t, id)["S01E01"]["file"].(map[string]any); f == nil || f["size"].(float64) != 1<<30 {
		t.Fatalf("setup: the held import already touched S01E01: %v", f)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]any{"action": "import_anyway"}, nil), http.StatusAccepted)
	importDecided(t, w.filmWorld, dl, "the pack's import")
	after, _ := w.episodes(t, id)["S01E01"]["file"].(map[string]any)
	if after == nil || after["size"].(float64) != 1<<30 {
		t.Fatalf("Import anyway on the doesn't-fit card (which named S01E02 to S01E06 only) replaced S01E01's own file, left out as not an upgrade: now %v (%v)",
			after["size"], after["sceneName"])
	}
	for n := 2; n <= 6; n++ {
		if f, _ := w.episodes(t, id)[fmt.Sprintf("S01E%02d", n)]["file"].(map[string]any); f == nil || f["size"].(float64) != 21<<30 {
			t.Errorf("S01E%02d, named on the card, didn't go in: %v", n, f)
		}
	}
}

// An answer given while the import that raised the card is still finishing
// (its history written, the autopilot told) joined that import's job, which
// had read the download already, and was lost: the download waited as
// "completed" with nothing to import it.
func TestAnAnswerGivenWhileItsImportFinishesIsntLost(t *testing.T) {
	t.Parallel()
	big := "Northlight.2024.1080p.BluRay.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{{Title: big, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: big + ".mkv", Size: 42 << 30}}}}, nil)
	setSizeMode(t, w, "off")
	answered := make(chan int, 1)
	var once sync.Once
	held := w.h.app.Importer.AfterBlocked
	w.h.app.Importer.AfterBlocked = func(ctx context.Context, d dbgen.Download, b *importer.Blocked) {
		held(ctx, d, b)
		if b.Code == importer.CodeDoesntFit {
			once.Do(func() {
				answered <- w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", d.ID), map[string]string{"action": "import_anyway"}, nil).StatusCode
			})
		}
	}
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	select {
	case code := <-answered:
		if code != http.StatusAccepted {
			t.Fatalf("Import anyway, pressed as the card came up: %d", code)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the import was never held as doesn't fit")
	}
	waitFor(t, "the import the person allowed", 30*time.Second, func() bool {
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film)
		return film["state"] == "ondisk"
	})
}

// A card's button sent to another card (a second device, a page drawn
// before the card changed) was taken as that card's answer: Import anyway
// landing on the recycle card deleted the old file for good, though only
// "Replace without keeping the old file", with its confirm, says to. A
// button the card on record doesn't offer is refused, and answers nothing.
func TestImportAnywayOnTheRecycleCardIsRefused(t *testing.T) {
	t.Parallel()
	w, id, dl, first := heldUpgrade(t)
	var old string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT path FROM media_files WHERE kind = 'film' AND item_id = ?`, id).Scan(&old)
	if status, code := answer(t, w, dl, "import_anyway"); status != "blocked" || code != "recycle_failed" {
		t.Fatalf("setup: after Import anyway the download is %s %q, want held as recycle_failed", status, code)
	}
	resp := w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": "import_anyway"}, nil)
	importDecided(t, w, dl, "the download left as it was")
	code, answered, _ := cardOf(t, w, dl)
	if resp.StatusCode != http.StatusUnprocessableEntity || code != "recycle_failed" || len(answered) != 1 {
		t.Errorf("Import anyway sent to the recycle card: HTTP %d, card %q, answered %v; want 422, the recycle card, [doesnt_fit]", resp.StatusCode, code, answered)
	}
	if _, err := os.Stat(filepath.FromSlash(old)); err != nil {
		t.Fatalf("the old file %s is gone: %v", first, err)
	}
}

// The other way round: Replace without keeping the old file sent to the
// doesn't-fit card let the file that doesn't fit in, kept.
func TestReplaceDeleteOnTheDoesntFitCardIsRefused(t *testing.T) {
	t.Parallel()
	w, id, dl, first := heldUpgrade(t)
	resp := w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": "replace_delete"}, nil)
	importDecided(t, w, dl, "the download left as it was")
	code, answered, _ := cardOf(t, w, dl)
	if resp.StatusCode != http.StatusUnprocessableEntity || code != "doesnt_fit" || len(answered) != 0 {
		t.Errorf("Replace without keeping sent to the doesn't-fit card: HTTP %d, card %q, answered %v; want 422, the doesn't-fit card, none", resp.StatusCode, code, answered)
	}
	if file, _ := fileFitOf(t, w, id); file["sceneName"] != first {
		t.Fatalf("the file that doesn't fit went in: the film's file is %v", file["sceneName"])
	}
}
