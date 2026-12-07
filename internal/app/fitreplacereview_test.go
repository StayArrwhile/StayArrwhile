package app_test

// The Replace dialog against what a review found it got wrong: each test
// failed before its fix.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Keep this file, said while the replacement is still downloading: the kept
// file was replaced all the same. The copy is judged as any upgrade is, and
// a kept file's own Replace is refused in words.
func TestAFileKeptWhileItsReplacementDownloadsIsntReplaced(t *testing.T) {
	t.Parallel()
	big, small := "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{sized(big, 42_390_678_232, 812001), sized(small, 8<<30, 812001)}, nil)
	w.torznab.Hide(map[int]bool{1: true})
	id := addWithFile(t, w, 812001, "HD-1080p")
	w.torznab.Hide(nil)
	sizeFormatScore(t, w, "HD-1080p", -10000)
	waitMisfits(t, w, 1)
	w.qbit.Stick(small, testfakes.Stuck{State: "downloading", Seeds: 9, Speed: 1 << 20})
	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true", id), nil, &rs), http.StatusOK)
	guid, idx, _ := rs.pick()
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/films/%d/releases/grab", id), map[string]any{"guid": guid, "indexerId": idx, "replace": true}, nil), http.StatusCreated)
	// The owner thinks again: Keep this file.
	var kept struct{ Changed int }
	expect(t, w.c.do("POST", "/api/v1/fit/keep", map[string]any{"kind": "film", "id": id, "kept": true}, &kept), http.StatusOK)
	if _, fit := fileFitOf(t, w, id); kept.Changed != 1 || fit == nil || fit["kept"] != true {
		t.Fatalf("keep changed %d, fit %v", kept.Changed, fit)
	}
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true", id), nil, nil), http.StatusConflict)
	w.qbit.Unstick(small)
	var status string
	waitFor(t, "the copy's import decided", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status FROM downloads WHERE title = ?`, small).Scan(&status)
		return status == "blocked" || status == "imported"
	})
	if file, _ := fileFitOf(t, w, id); file["sceneName"] == small {
		t.Fatalf("the file the owner chose to keep was replaced by %s", small)
	}
}

// A season whose files all don't fit, one of them kept: the season's
// Replace took a pack over all of them, the kept one too.
func TestASeasonPackDoesntReplaceAKeptEpisodeFile(t *testing.T) {
	t.Parallel()
	bigPack, smallPack := "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP", "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-NTb"
	files := func(group string, size int64) []testfakes.TorrentFile {
		var out []testfakes.TorrentFile
		for n := 1; n <= 6; n++ {
			out = append(out, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-%s.mkv", n, group), Size: size})
		}
		return out
	}
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: bigPack, Size: 120 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files("GRP", 20<<30)},
		{Title: smallPack, Size: 6 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files("NTb", 1<<30)},
	})
	w.torznab.Hide(map[int]bool{1: true})
	tvMax(t, w, "WEBDL-1080p", 0)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["TV HD-1080p"], "search": true})
	id := sr["id"].(float64)
	waitFor(t, "the season imported", 30*time.Second, func() bool {
		eps := w.episodes(t, id)
		for n := 1; n <= 6; n++ {
			if eps[fmt.Sprintf("S01E%02d", n)]["state"] != "ondisk" {
				return false
			}
		}
		return true
	})
	tvMax(t, w, "WEBDL-1080p", 130)
	waitFor(t, "every file flagged", 15*time.Second, func() bool {
		eps := w.episodes(t, id)
		for n := 1; n <= 6; n++ {
			if f, _ := eps[fmt.Sprintf("S01E%02d", n)]["file"].(map[string]any); f == nil || f["fit"] == nil {
				return false
			}
		}
		return true
	})
	e3 := w.episodes(t, id)["S01E03"]
	var kept struct{ Changed int }
	expect(t, w.c.do("POST", "/api/v1/fit/keep", map[string]any{"kind": "series", "id": int64(id), "episodeIds": []int64{int64(e3["id"].(float64))}, "kept": true}, &kept), http.StatusOK)
	if kept.Changed != 1 {
		t.Fatalf("keep changed %d", kept.Changed)
	}
	w.torznab.Hide(nil)
	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/series/%s/releases?season=1&replace=true", jsonNum(id)), nil, &rs), http.StatusOK)
	for _, d := range rs.Decisions {
		if d.Candidate.Title == smallPack && d.Replace {
			t.Fatalf("the season's Replace offers the pack as a copy over the kept S01E03: %+v", d)
		}
	}
}

// A manual search for a series that isn't there answered as a grab the
// download client refused (502); it is "not found" again.
func TestASeriesSearchForASeriesThatIsntThereIsNotFound(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	if got := w.c.do("GET", "/api/v1/series/999999/releases?season=1", nil, nil).StatusCode; got != http.StatusNotFound {
		t.Fatalf("status %d", got)
	}
	if got := w.c.do("GET", "/api/v1/series/999999/releases?season=1&replace=true", nil, nil).StatusCode; got != http.StatusNotFound {
		t.Fatalf("the replace search: status %d", got)
	}
}

// A household member's view of a film leaves out why a file doesn't fit
// and the file's release name, but was sent what the file replaced, and why
// that one didn't fit.
func TestAMemberIsntToldWhatTheFileReplaced(t *testing.T) {
	t.Parallel()
	big, small := "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{sized(big, 42_390_678_232, 812001), sized(small, 8<<30, 812001)}, nil)
	w.torznab.Hide(map[int]bool{1: true})
	id := addWithFile(t, w, 812001, "HD-1080p")
	w.torznab.Hide(nil)
	sizeFormatScore(t, w, "HD-1080p", -10000)
	waitMisfits(t, w, 1)
	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true", id), nil, &rs), http.StatusOK)
	guid, idx, _ := rs.pick()
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/films/%d/releases/grab", id), map[string]any{"guid": guid, "indexerId": idx, "replace": true}, nil), http.StatusCreated)
	waitFor(t, "the copy in place", 30*time.Second, func() bool {
		file, _ := fileFitOf(t, w, id)
		return file["sceneName"] == small
	})
	if file, _ := fileFitOf(t, w, id); file["replaced"] == nil {
		t.Fatalf("setup: the owner isn't told what the file replaced: %v", file)
	}
	sam, samID := invite(t, w.h, w.c, "Sam", "member")
	expect(t, w.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": []string{"discover", "requests", "overview", "films"}}, nil), http.StatusOK)
	var film map[string]any
	expect(t, sam.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film), http.StatusOK)
	file, _ := film["file"].(map[string]any)
	if file == nil {
		t.Fatalf("the member sees no file: %v", film)
	}
	if file["replaced"] != nil {
		t.Fatalf("a member is sent what the file replaced and why: %v", file["replaced"])
	}
}

// A season pack grabbed as a replace; one episode's file is kept while it
// downloads, and the pack's files turn out not to fit either (listed at 6
// GiB, really 21 GiB each): the import is held as "the replacement doesn't
// fit either", naming five files. Import anyway on that card replaced the
// kept sixth too; only Replace anyway on the kept_file card may.
func TestImportAnywayOnAnotherCardLeavesAKeptEpisode(t *testing.T) {
	t.Parallel()
	bigPack, liarPack := "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP", "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-NTb"
	files := func(group string, size int64) []testfakes.TorrentFile {
		var out []testfakes.TorrentFile
		for n := 1; n <= 6; n++ {
			out = append(out, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-%s.mkv", n, group), Size: size})
		}
		return out
	}
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: bigPack, Size: 120 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files("GRP", 20<<30)},
		{Title: liarPack, Size: 6 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files("NTb", 21<<30)},
	})
	// The import's guard is what this is about: "Sizes the indexer got wrong"
	// would stop the pack while it downloads, so it is Off here.
	var ap map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/settings", nil, &ap), http.StatusOK)
	ap["size"].(map[string]any)["mode"] = "off"
	expect(t, w.c.do("PUT", "/api/v1/autopilot/settings", ap, nil), http.StatusOK)
	w.torznab.Hide(map[int]bool{1: true})
	tvMax(t, w, "WEBDL-1080p", 0)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["TV HD-1080p"], "search": true})
	id := sr["id"].(float64)
	waitFor(t, "the season imported", 30*time.Second, func() bool {
		eps := w.episodes(t, id)
		for n := 1; n <= 6; n++ {
			if eps[fmt.Sprintf("S01E%02d", n)]["state"] != "ondisk" {
				return false
			}
		}
		return true
	})
	tvMax(t, w, "WEBDL-1080p", 130)
	waitFor(t, "every file flagged", 15*time.Second, func() bool {
		eps := w.episodes(t, id)
		for n := 1; n <= 6; n++ {
			if f, _ := eps[fmt.Sprintf("S01E%02d", n)]["file"].(map[string]any); f == nil || f["fit"] == nil {
				return false
			}
		}
		return true
	})
	w.torznab.Hide(nil)
	w.qbit.Stick(liarPack, testfakes.Stuck{State: "downloading", Seeds: 9, Speed: 1 << 20})
	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/series/%s/releases?season=1&replace=true", jsonNum(id)), nil, &rs), http.StatusOK)
	guid, idx, title := rs.pick()
	if title != liarPack {
		t.Fatalf("setup: the season's Replace picks %q: %+v", title, rs.Decisions)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/series/%s/releases/grab", jsonNum(id)),
		map[string]any{"guid": guid, "indexerId": idx, "replace": true, "season": 1}, nil), http.StatusCreated)
	e3 := w.episodes(t, id)["S01E03"]
	expect(t, w.c.do("POST", "/api/v1/fit/keep", map[string]any{"kind": "series", "id": int64(id), "episodeIds": []int64{int64(e3["id"].(float64))}, "kept": true}, nil), http.StatusOK)
	w.qbit.Unstick(liarPack)
	var dl int64
	var code string
	waitFor(t, "the pack held", 30*time.Second, func() bool {
		var status string
		dl, status, code = heldCard(t, w.filmWorld, liarPack)
		return status == "blocked"
	})
	var bj string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT blocked_json FROM downloads WHERE id = ?`, dl).Scan(&bj)
	t.Logf("held as %s: %s", code, bj)
	if code != "doesnt_fit" {
		t.Fatalf("setup: held as %q, not doesnt_fit", code)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]any{"action": "import_anyway"}, nil), http.StatusAccepted)
	waitFor(t, "S01E01 replaced", 30*time.Second, func() bool {
		f, _ := w.episodes(t, id)["S01E01"]["file"].(map[string]any)
		return f != nil && f["size"].(float64) > 20<<30
	})
	if f := w.episodes(t, id)["S01E03"]["file"].(map[string]any); f["size"].(float64) > 20<<30 {
		t.Fatalf("Import anyway on the doesn't-fit card (which never named S01E03) replaced the kept S01E03: now %v bytes", f["size"])
	}
}

// S01E01's file is 2160p and S01E02's 1080p, and neither fits. The series'
// floor was the lowest of its files: Replace on S01E01 took a 1080p copy
// with "lower" off, and a 720p one (two steps) with it on. Each file is held
// to its own resolution, and one step down.
func TestAnEpisodesReplaceIsHeldToItsOwnFile(t *testing.T) {
	t.Parallel()
	e1uhd, e2hd := "Undertow.S01E01.2160p.WEB-DL.DDP5.1.H.265-GRP", "Undertow.S01E02.1080p.WEB-DL.DDP5.1.H.264-GRP"
	e1hd, e1sd := "Undertow.S01E01.1080p.WEB-DL.DDP5.1.H.264-NTb", "Undertow.S01E01.720p.WEB-DL.DDP5.1.H.264-NTb"
	rel := func(title string, size int64) testfakes.Release {
		return testfakes.Release{Title: title, Size: size, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001,
			Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: size}}}
	}
	w := newSeriesWorld(t, []testfakes.Release{rel(e1uhd, 20<<30), rel(e2hd, 20<<30), rel(e1hd, 1<<30), rel(e1sd, 700<<20)})
	w.torznab.Hide(map[int]bool{2: true, 3: true})
	tvMax(t, w, "WEBDL-1080p", 0)
	tvMax(t, w, "WEBDL-2160p", 0)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["Any"], "search": true})
	id := sr["id"].(float64)
	waitFor(t, "S01E01 and S01E02 imported", 30*time.Second, func() bool {
		eps := w.episodes(t, id)
		return eps["S01E01"]["state"] == "ondisk" && eps["S01E02"]["state"] == "ondisk"
	})
	tvMax(t, w, "WEBDL-1080p", 130)
	tvMax(t, w, "WEBDL-2160p", 130)
	var e1 map[string]any
	waitFor(t, "both files flagged", 15*time.Second, func() bool {
		eps := w.episodes(t, id)
		e1 = eps["S01E01"]
		f1, _ := eps["S01E01"]["file"].(map[string]any)
		f2, _ := eps["S01E02"]["file"].(map[string]any)
		return f1 != nil && f1["fit"] != nil && f2 != nil && f2["fit"] != nil
	})
	f1 := e1["file"].(map[string]any)
	t.Logf("S01E01's file: %v, %v bytes", f1["quality"], f1["size"])
	w.torznab.Hide(nil)
	var rs replaceSearch
	url := fmt.Sprintf("/api/v1/series/%s/releases?episodeId=%s&replace=true", jsonNum(id), jsonNum(e1["id"].(float64)))
	expect(t, w.c.do("GET", url, nil, &rs), http.StatusOK)
	if rs.Replace.Resolution != 2160 || rs.Replace.LowerTo != 1080 {
		t.Errorf("the dialog isn't told S01E01's own resolution: %+v", rs.Replace)
	}
	bad := ""
	for _, d := range rs.Decisions {
		t.Logf("  %s replace=%v rec=%v %v", d.Candidate.Title, d.Replace, d.Recommended, d.Rejections)
		if d.Candidate.Title == e1hd && d.Replace && len(d.Rejections) == 0 {
			bad = "with lower off, the 1080p copy is a copy that fits over S01E01's 2160p file"
		}
	}
	expect(t, w.c.do("GET", url+"&lower=true", nil, &rs), http.StatusOK)
	t.Logf("lower: resolution %d, lowerTo %d, lower %v", rs.Replace.Resolution, rs.Replace.LowerTo, rs.Replace.Lower)
	for _, d := range rs.Decisions {
		t.Logf("  %s replace=%v rec=%v %v", d.Candidate.Title, d.Replace, d.Recommended, d.Rejections)
		if d.Candidate.Title == e1sd && d.Replace && len(d.Rejections) == 0 {
			bad += "; with lower on (one step), the 720p copy is a copy that fits over S01E01's 2160p file"
		}
	}
	if bad != "" {
		t.Fatal(bad)
	}
	// Search again with the switch on runs both searches; when the
	// switch-off one ends last, the 1080p copy shown with the switch on is
	// still the one the grab takes, judged by the search it came from.
	guid, idx, title := rs.pick()
	if title != e1hd {
		t.Fatalf("setup: with lower on the dialog shows %q", title)
	}
	expect(t, w.c.do("GET", url, nil, nil), http.StatusOK)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/series/%s/releases/grab", jsonNum(id)),
		map[string]any{"guid": guid, "indexerId": idx, "replace": true, "lower": true, "episodeId": e1["id"]}, nil), http.StatusCreated)
}

// heldCard reads a download's state and, when it is held, its card's code.
func heldCard(t *testing.T, w *filmWorld, title string) (id int64, status, code string) {
	t.Helper()
	var bj string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT id, status, blocked_json FROM downloads WHERE title = ?`, title).Scan(&id, &status, &bj)
	var b struct{ Code string }
	_ = json.Unmarshal([]byte(bj), &b)
	return id, status, b.Code
}
