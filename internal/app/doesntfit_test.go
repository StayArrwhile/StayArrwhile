package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// filmPage is the Films grid's answer, as far as these tests read it.
type filmPage struct {
	Items []struct {
		ID     int64  `json:"id"`
		Title  string `json:"title"`
		Misfit bool   `json:"misfit"`
		State  string `json:"state"`
	} `json:"items"`
	Total   int `json:"total"`
	Misfits int `json:"misfits"`
}

// fileFitOf reads a film's file and why it doesn't fit (nil: it fits).
func fileFitOf(t *testing.T, w *filmWorld, id int64) (file map[string]any, fit map[string]any) {
	t.Helper()
	var film map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film), http.StatusOK)
	file, _ = film["file"].(map[string]any)
	if file == nil {
		t.Fatalf("film %d has no file: %v", id, film)
	}
	fit, _ = file["fit"].(map[string]any)
	return file, fit
}

func reasonTexts(fit map[string]any) string {
	var out []string
	for _, r := range fit["reasons"].([]any) {
		out = append(out, r.(map[string]any)["text"].(string))
	}
	return strings.Join(out, " | ")
}

// sizeFormatScore sets "Size: over 10 GB"'s score in a profile, as the
// Profiles screen saves it.
func sizeFormatScore(t *testing.T, w *filmWorld, profile string, score int) {
	t.Helper()
	var formats []map[string]any
	expect(t, w.c.do("GET", "/api/v1/custom-formats", nil, &formats), http.StatusOK)
	id := ""
	for _, f := range formats {
		if f["name"] == "Size: over 10 GB" {
			id = fmt.Sprint(f["id"])
		}
	}
	if id == "" {
		t.Fatalf("no default size format in %v", formats)
	}
	var p map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/profiles/%d", w.profiles[profile]), nil, &p), http.StatusOK)
	scores, _ := p["formatScores"].(map[string]any)
	if scores == nil {
		scores = map[string]any{}
	}
	scores[id] = score
	p["formatScores"] = scores
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%d", w.profiles[profile]), p, nil), http.StatusOK)
}

// A film grabbed before its profile had a size format (as when sizes were
// misread) is in the library at 42.4 GB. Once the owner scores "Size: over
// 10 GB" at -10000, the check finds it: the Films filter and its count list
// it, and its page says why in words. A film that fits isn't touched, and
// once the score goes the film fits again.
func TestAFilmThatNoLongerFitsItsProfileIsFlaggedWithWhy(t *testing.T) {
	t.Parallel()
	release := func(title string, size int64, tmdb int) testfakes.Release {
		return testfakes.Release{Title: title, Size: size, Age: 72 * time.Hour, Seeders: 90, TMDbID: tmdb,
			Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: size}}}
	}
	w := newFilmWorld(t, []testfakes.Release{
		release("Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", 42_390_678_232, 812001),
		release("Glass.Harbour.2025.1080p.BluRay.x264-SPARKS", 8<<30, 812002),
	}, nil)
	ids := map[int64]int64{}
	for _, tmdb := range []int64{812001, 812002} {
		var film map[string]any
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": tmdb, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, &film), http.StatusCreated)
		ids[tmdb] = int64(film["id"].(float64))
	}
	var page filmPage
	waitFor(t, "both films imported", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films?state=ondisk", nil, &page)
		return page.Total == 2
	})
	if page.Misfits != 0 {
		t.Fatalf("before the size format, %d films don't fit", page.Misfits)
	}

	sizeFormatScore(t, w, "HD-1080p", -10000)
	waitFor(t, "the check to flag the 42.4 GB film", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films?fit=misfit", nil, &page)
		return page.Total == 1
	})
	if page.Items[0].ID != ids[812001] || !page.Items[0].Misfit || page.Misfits != 1 {
		t.Fatalf("Doesn't fit lists %+v (count %d), want Northlight alone", page.Items, page.Misfits)
	}
	_, fit := fileFitOf(t, w, ids[812001])
	if fit == nil {
		t.Fatal("Northlight's file has no reasons")
	}
	got := reasonTexts(fit)
	for _, want := range []string{"42.4 GB, which your “Size: over 10 GB” format scores -10000", "Scores -10000, under HD-1080p's minimum of 0"} {
		if !strings.Contains(got, want) {
			t.Errorf("reasons %q, want %q", got, want)
		}
	}
	if fit["kept"] != false {
		t.Errorf("a file the check found is kept: %v", fit)
	}
	if _, fit := fileFitOf(t, w, ids[812002]); fit != nil {
		t.Errorf("Glass Harbour's 8 GiB file doesn't fit: %v", fit)
	}
	w.c.do("GET", "/api/v1/films", nil, &page)
	for _, it := range page.Items {
		if it.Misfit != (it.ID == ids[812001]) {
			t.Errorf("%s: misfit %v", it.Title, it.Misfit)
		}
	}

	sizeFormatScore(t, w, "HD-1080p", 0)
	waitFor(t, "the film to fit again", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films?fit=misfit", nil, &page)
		return page.Total == 0 && page.Misfits == 0
	})

	// Moved to a profile that scores the size format by default, the film is
	// checked again at once: nothing about the profiles changed.
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", ids[812001]), map[string]any{
		"monitored": true, "profileId": w.profiles["HD Space Saver"], "minimumAvailability": "released",
	}, nil), http.StatusOK)
	waitFor(t, "the moved film to be checked", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films?fit=misfit", nil, &page)
		return page.Total == 1 && page.Items[0].ID == ids[812001]
	})
	if _, fit := fileFitOf(t, w, ids[812001]); fit == nil || !strings.Contains(reasonTexts(fit), "under HD Space Saver's minimum of 0") {
		t.Errorf("after the move: %v", fit)
	}
}

// A release whose file isn't what its name and size said (here 42 GiB under
// an 8 GiB release) is held before it goes in, even as the film's first
// file: the reasons say why, "Block and search again" keeps it from coming
// back and "Import anyway" takes it, kept as it is.
func TestAnImportThatDoesntFitWaitsForAPerson(t *testing.T) {
	t.Parallel()
	title := "Northlight.2024.1080p.BluRay.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{{
		Title: title, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 42 << 30}},
	}}, nil)
	// The size check would stop it while it downloads (realsize_test.go);
	// here the import guard is what is tested.
	setSizeMode(t, w, "off")
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))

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
	waitFor(t, "a held import", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "blocked"
	})
	b := q.Items[0].Blocked
	if b == nil || b.Code != "doesnt_fit" || b.Title != "Import blocked: this copy doesn't fit HD Space Saver" ||
		!strings.Contains(b.Detail, "45.1 GB, which your “Size: over 10 GB” format scores -10000") {
		t.Fatalf("held = %+v", b)
	}
	var actions []string
	for _, c := range b.Choices {
		actions = append(actions, c.Action+"="+c.Label)
	}
	if strings.Join(actions, ",") != "blocklist_search=Block and search again,import_anyway=Import anyway,remove=Remove download" {
		t.Fatalf("choices = %v", actions)
	}
	// Held, the film has no file yet; the autopilot doesn't try it again.
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film), http.StatusOK)
	if film["file"] != nil {
		t.Fatalf("the film has a file while its import is held: %v", film["file"])
	}

	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", q.Items[0].ID), map[string]string{"action": "import_anyway"}, nil), http.StatusAccepted)
	waitFor(t, "the import a person allowed", 20*time.Second, func() bool {
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film)
		return film["state"] == "ondisk"
	})
	_, fit := fileFitOf(t, w, id)
	if fit == nil || fit["kept"] != true || !strings.Contains(reasonTexts(fit), "format scores -10000") {
		t.Fatalf("the file imported anyway: fit %v", fit)
	}
	var page filmPage
	expect(t, w.c.do("GET", "/api/v1/films?fit=misfit", nil, &page), http.StatusOK)
	if page.Total != 1 || page.Misfits != 1 {
		t.Errorf("Doesn't fit after Import anyway: %+v", page)
	}
}

// A season pack's episodes go in one by one: the ones that fit are
// imported, and one far over its size limit is left out, with why.
func TestAPackImportsTheEpisodesThatFitAndLeavesOutOneThatDoesnt(t *testing.T) {
	t.Parallel()
	pack := "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP"
	var files []testfakes.TorrentFile
	for n := 1; n <= 6; n++ {
		size := int64(1 << 30)
		if n == 3 {
			size = 20 << 30
		}
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", n), Size: size})
	}
	w := newSeriesWorld(t, []testfakes.Release{{Title: pack, Size: 9 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files}})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["TV HD-1080p"], "search": true})
	id := sr["id"].(float64)

	waitFor(t, "five episodes imported", 30*time.Second, func() bool {
		eps := w.episodes(t, id)
		n := 0
		for _, label := range []string{"S01E01", "S01E02", "S01E04", "S01E05", "S01E06"} {
			if eps[label]["state"] == "ondisk" {
				n++
			}
		}
		return n == 5
	})
	if e3 := w.episodes(t, id)["S01E03"]; e3["state"] == "ondisk" {
		t.Fatalf("the 20 GiB episode was imported: %v", e3)
	}
	var hist []map[string]any
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(id)+"/history", nil, &hist), http.StatusOK)
	said := false
	for _, h := range hist {
		if h["event"] != "ignored" {
			continue
		}
		for _, s := range h["data"].(map[string]any)["skipped"].([]any) {
			said = said || strings.Contains(s.(string), "S01E03") && strings.Contains(s.(string), "doesn't fit TV HD-1080p") &&
				strings.Contains(s.(string), "over the 7.1 GB limit for WEBDL-1080p on 1 episode (52 min)")
		}
	}
	if !said {
		t.Errorf("history doesn't say why S01E03 was left out: %v", hist)
	}
}
