package app_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// sized is a release whose file is as big as it says.
func sized(title string, size int64, tmdb int) testfakes.Release {
	return testfakes.Release{Title: title, Size: size, Age: 72 * time.Hour, Seeders: 90, TMDbID: tmdb,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: size}}}
}

// replaceSearch is the Replace dialog's search.
type replaceSearch struct {
	Decisions []struct {
		Candidate struct {
			GUID, Title string
			IndexerID   int
			Size        int64
		}
		Recommended bool
		Replace     bool
		Rejections  []struct{ Code, Message string }
	}
	Replace struct {
		Size        int64
		Quality     string
		Release     string
		Lower       bool
		RecycleBin  string
		RecycleDays int
		Fit         struct{ Reasons []struct{ Code, Text string } }
	}
}

func (rs replaceSearch) pick() (guid string, idx int, title string) {
	for _, d := range rs.Decisions {
		if d.Recommended {
			return d.Candidate.GUID, d.Candidate.IndexerID, d.Candidate.Title
		}
	}
	return "", 0, ""
}

// addWithFile adds a film and waits for its first file.
func addWithFile(t *testing.T, w *filmWorld, tmdb int64, profile string) int64 {
	t.Helper()
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": tmdb, "profileId": w.profiles[profile], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	waitFor(t, "the film's first file", 30*time.Second, func() bool {
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film)
		return film["state"] == "ondisk"
	})
	return id
}

func waitMisfits(t *testing.T, w *filmWorld, n int) {
	t.Helper()
	waitFor(t, fmt.Sprintf("%d films that don't fit", n), 15*time.Second, func() bool {
		var page filmPage
		w.c.do("GET", "/api/v1/films?fit=misfit", nil, &page)
		return page.Total == n
	})
}

// A film grabbed at 42.4 GB before its profile scored "Size: over 10 GB" is
// flagged; the Replace dialog finds an 8 GiB copy at the same resolution
// and grabs it; the copy goes in over the 42.4 GB file, which goes to the
// recycle bin, and the page says what it replaced. Then neither the upgrade
// search nor RSS takes the big release back, and a film that fits has
// nothing to replace.
func TestAFilmOverItsSizeFormatIsReplacedByASmallerCopy(t *testing.T) {
	t.Parallel()
	big, small := "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{sized(big, 42_390_678_232, 812001), sized(small, 8<<30, 812001),
		sized("Glass.Harbour.2025.1080p.BluRay.x264-SPARKS", 8<<30, 812002)}, nil)
	w.torznab.Hide(map[int]bool{1: true}) // only the big copy is out at first
	id := addWithFile(t, w, 812001, "HD-1080p")
	harbour := addWithFile(t, w, 812002, "HD-1080p")
	w.torznab.Hide(nil)
	sizeFormatScore(t, w, "HD-1080p", -10000)
	waitMisfits(t, w, 1)

	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true", id), nil, &rs), http.StatusOK)
	guid, idx, title := rs.pick()
	if title != small || rs.Replace.Release != big || rs.Replace.Size != 42_390_678_232 || rs.Replace.RecycleBin == "" || len(rs.Replace.Fit.Reasons) == 0 {
		t.Fatalf("the dialog picks %q over %+v", title, rs.Replace)
	}
	for _, d := range rs.Decisions {
		if d.Candidate.Title == big && (len(d.Rejections) == 0 || d.Rejections[0].Code != "cf_score_below_min") {
			t.Errorf("the 42.4 GB release offered again: %+v", d)
		}
	}
	// Grabbed from the ordinary search's results, it isn't a replace.
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/films/%d/releases/grab", id), map[string]any{"guid": guid, "indexerId": idx}, nil), http.StatusConflict)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/films/%d/releases/grab", id), map[string]any{"guid": guid, "indexerId": idx, "replace": true}, nil), http.StatusCreated)

	var film map[string]any
	waitFor(t, "the copy that fits in place", 30*time.Second, func() bool {
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film)
		f, _ := film["file"].(map[string]any)
		return f != nil && f["sceneName"] == small
	})
	file := film["file"].(map[string]any)
	rp, _ := file["replaced"].(map[string]any)
	if file["fit"] != nil || rp == nil || rp["fromRelease"] != big {
		t.Fatalf("after the replace: fit %v, replaced %v", file["fit"], rp)
	}
	bin, _ := os.ReadDir(filepath.Join(w.media, ".recycle"))
	if len(bin) == 0 {
		t.Error("the 42.4 GB file didn't go to the recycle bin")
	}
	waitMisfits(t, w, 0)

	// Never back: the upgrade search and RSS see the big release again.
	runJob(t, w.c, "upgrade_search")
	runJob(t, w.c, "rss_sync")
	if got := w.qbit.Added(); len(got) != 3 {
		t.Fatalf("grabs after the replace: %v", got)
	}
	// A film that fits has nothing to replace.
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true", harbour), nil, nil), http.StatusConflict)
	var plan struct{ Files, Asked int }
	expect(t, w.c.do("POST", "/api/v1/fit/replace", map[string]any{"kind": "film", "ids": []int64{harbour, id}}, &plan), http.StatusOK)
	if plan.Files != 0 || plan.Asked != 0 {
		t.Errorf("Replace for films that fit asked for %+v", plan)
	}
}

// An AI-upscaled "2160p" file, once the profile scores upscales down, is
// replaced by a real 1080p BluRay: by default a copy stays at the file's
// resolution, so the dialog offers it only when a lower quality is allowed.
func TestAnAIUpscaleIsReplacedByARealBluRay(t *testing.T) {
	t.Parallel()
	upscale, bluray := "Northlight.2024.Open.Matte.2160p.AI.Upscaled.WEB-DL.60FPS.AV1-GRP", "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{sized(upscale, 8<<30, 812001), sized(bluray, 7<<30, 812001)}, nil)
	id := addWithFile(t, w, 812001, "Any") // the "2160p" ranks first
	var made map[string]any
	expect(t, w.c.do("POST", "/api/v1/custom-formats", map[string]any{
		"id": 0, "name": "Upscaled", "includeCustomFormatWhenRenaming": false,
		"specifications": []map[string]any{{"name": "AI upscale", "implementation": "ReleaseTitleSpecification", "negate": false, "required": false, "value": `\bAI[ ._-]?Upscal`}},
	}, &made), http.StatusCreated)
	var p map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/profiles/%d", w.profiles["Any"]), nil, &p), http.StatusOK)
	scores, _ := p["formatScores"].(map[string]any)
	if scores == nil {
		scores = map[string]any{}
	}
	scores[fmt.Sprint(made["id"])] = -10000
	p["formatScores"] = scores
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%d", w.profiles["Any"]), p, nil), http.StatusOK)
	waitMisfits(t, w, 1)
	// Select mode's confirm, with a lower quality ticked, says how far.
	var plan struct{ Summary string }
	expect(t, w.c.do("POST", "/api/v1/fit/replace", map[string]any{"kind": "film", "ids": []int64{id}, "lower": true, "dryRun": true}, &plan), http.StatusOK)
	if !strings.Contains(plan.Summary, "up to 1 may go lower: 1 from 2160p to 1080p") {
		t.Errorf("the confirm says %q", plan.Summary)
	}

	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true", id), nil, &rs), http.StatusOK)
	if _, _, title := rs.pick(); title != "" {
		t.Fatalf("at the file's own resolution it picks %q", title)
	}
	said := false
	for _, d := range rs.Decisions {
		for _, rj := range d.Rejections {
			said = said || (d.Candidate.Title == bluray && rj.Code == "lower_than_file" && strings.Contains(rj.Message, "1080p is lower than your file's 2160p"))
		}
	}
	if !said {
		t.Fatalf("the BluRay isn't held back as a lower quality: %+v", rs.Decisions)
	}
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true&lower=true", id), nil, &rs), http.StatusOK)
	guid, idx, title := rs.pick()
	if title != bluray || !rs.Replace.Lower {
		t.Fatalf("with a lower quality allowed it picks %q (%+v)", title, rs.Replace)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/films/%d/releases/grab", id), map[string]any{"guid": guid, "indexerId": idx, "replace": true}, nil), http.StatusCreated)
	var film map[string]any
	waitFor(t, "the BluRay in place of the upscale", 30*time.Second, func() bool {
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film)
		f, _ := film["file"].(map[string]any)
		return f != nil && f["quality"] == "Bluray-1080p"
	})
	if rp, _ := film["file"].(map[string]any)["replaced"].(map[string]any); rp == nil || rp["fromRelease"] != upscale {
		t.Errorf("replaced = %v", rp)
	}
	waitMisfits(t, w, 0)
}

// The Needs you card names the files that don't fit; Not now keeps them off
// it. Select mode's Replace asks for a copy, the replace job searches, and
// when nothing fits it says so, with when, and the file stays flagged and
// isn't offered again for a week.
func TestNothingThatFitsLeavesTheFileFlaggedWithWhen(t *testing.T) {
	t.Parallel()
	big := "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{sized(big, 42_390_678_232, 812001)}, nil)
	id := addWithFile(t, w, 812001, "HD-1080p")
	sizeFormatScore(t, w, "HD-1080p", -10000)
	waitMisfits(t, w, 1)
	ctx := context.Background()

	type cardList struct {
		Cards []struct {
			ID      int64
			Area    string
			Title   string
			Choices []struct{ Action string }
		}
	}
	w.h.app.Autopilot.LookAtFits(ctx)
	var cards cardList
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cards), http.StatusOK)
	if len(cards.Cards) != 1 || cards.Cards[0].Area != "fit" || cards.Cards[0].Title != "Northlight (2024)'s file doesn't fit its profile" {
		t.Fatalf("cards = %+v", cards.Cards)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/autopilot/cards/%d/resolve", cards.Cards[0].ID), map[string]string{"action": "later"}, nil), http.StatusAccepted)
	w.h.app.Autopilot.LookAtFits(ctx)
	expect(t, w.c.do("GET", "/api/v1/autopilot/cards", nil, &cards), http.StatusOK)
	if len(cards.Cards) != 0 {
		t.Fatalf("Not now, and the card is back: %+v", cards.Cards)
	}

	var plan struct {
		Files, Asked int
		Summary      string
		Skipped      map[string]int
	}
	expect(t, w.c.do("POST", "/api/v1/fit/replace", map[string]any{"kind": "film", "ids": []int64{id}, "dryRun": true}, &plan), http.StatusOK)
	if plan.Files != 1 || plan.Asked != 0 || !strings.Contains(plan.Summary, "42.4 GB now") || !strings.Contains(plan.Summary, "recycle bin") {
		t.Fatalf("dry run = %+v", plan)
	}
	expect(t, w.c.do("POST", "/api/v1/fit/replace", map[string]any{"kind": "film", "ids": []int64{id}}, &plan), http.StatusOK)
	if plan.Asked != 1 {
		t.Fatalf("asked = %+v", plan)
	}
	_, fit := fileFitOf(t, w, id)
	waitFor(t, "the replace job's verdict", 20*time.Second, func() bool {
		_, fit = fileFitOf(t, w, id)
		return fit != nil && fit["searchedAt"].(float64) > 0
	})
	if note, _ := fit["searchNote"].(string); !strings.Contains(note, "below the profile minimum") {
		t.Errorf("searchNote = %q", note)
	}
	if got := w.qbit.Added(); len(got) != 1 {
		t.Errorf("grabbed the big release again: %v", got)
	}
	expect(t, w.c.do("POST", "/api/v1/fit/replace", map[string]any{"kind": "film", "ids": []int64{id}, "dryRun": true}, &plan), http.StatusOK)
	if plan.Files != 0 || plan.Skipped["recent"] != 1 {
		t.Errorf("asked again within the week: %+v", plan)
	}
	waitMisfits(t, w, 1) // still flagged
}

// tvMax sets a series quality size's maximum (MB a minute; 0: none), as the
// Quality sizes screen saves it.
func tvMax(t *testing.T, w *seriesWorld, quality string, max float64) {
	t.Helper()
	var defs []map[string]any
	expect(t, w.c.do("GET", "/api/v1/quality-definitions?kind=tv", nil, &defs), http.StatusOK)
	for _, d := range defs {
		if d["title"] == quality {
			d["maxSize"] = max
			expect(t, w.c.do("PUT", "/api/v1/quality-definitions?kind=tv", []map[string]any{d}, nil), http.StatusOK)
			return
		}
	}
	t.Fatalf("no %s size", quality)
}

// An episode file far over its size limit (the limit was lowered after it
// came in) is replaced by a copy of that episode that fits; the season's
// other files stay as they are.
func TestAnEpisodeOverItsSizeLimitIsReplaced(t *testing.T) {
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
	single := "Undertow.S01E03.1080p.WEB-DL.DDP5.1.H.264-NTb"
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: pack, Size: 25 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files},
		{Title: single, Size: 1536 << 20, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001},
	})
	w.torznab.Hide(map[int]bool{1: true})
	tvMax(t, w, "WEBDL-1080p", 0) // no limit while the pack comes in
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
	var e3 map[string]any
	waitFor(t, "S01E03 flagged", 15*time.Second, func() bool {
		e3 = w.episodes(t, id)["S01E03"]
		f, _ := e3["file"].(map[string]any)
		return f != nil && f["fit"] != nil
	})
	for _, label := range []string{"S01E01", "S01E02", "S01E04"} {
		if f := w.episodes(t, id)[label]["file"].(map[string]any); f["fit"] != nil {
			t.Errorf("%s doesn't fit: %v", label, f["fit"])
		}
	}

	w.torznab.Hide(nil)
	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/series/%s/releases?episodeId=%s&replace=true", jsonNum(id), jsonNum(e3["id"].(float64))), nil, &rs), http.StatusOK)
	guid, idx, title := rs.pick()
	if title != single {
		t.Fatalf("the dialog picks %q: %+v", title, rs.Decisions)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/series/%s/releases/grab", jsonNum(id)), map[string]any{"guid": guid, "indexerId": idx, "replace": true}, nil), http.StatusCreated)
	waitFor(t, "the copy that fits in place", 30*time.Second, func() bool {
		f, _ := w.episodes(t, id)["S01E03"]["file"].(map[string]any)
		return f != nil && f["fit"] == nil && f["size"].(float64) < 2<<30
	})
	f := w.episodes(t, id)["S01E03"]["file"].(map[string]any)
	if rp, _ := f["replaced"].(map[string]any); rp == nil || rp["fromRelease"] != pack {
		t.Errorf("replaced = %v", f["replaced"])
	}
	if f2 := w.episodes(t, id)["S01E02"]["file"].(map[string]any); f2["replaced"] != nil {
		t.Errorf("S01E02 was replaced too: %v", f2)
	}
}
