package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// The Replace dialog with "Allow one step down" on can have a search with
// the switch off and one with it on running at once (Search again, the
// switch flipped on, off, on, or the page refreshing what it shows), and
// either may end last. The grab says which of the two answers its copy was
// picked from, and is judged by that one: the 1080p BluRay the switch-on
// search offered over an AI-upscaled "2160p" is grabbed whichever search
// ended last, and refused only when picked from the switch-off answer,
// which never offered it.
func TestAReplaceGrabIsJudgedByTheSearchItWasPickedFrom(t *testing.T) {
	t.Parallel()
	upscale := func(name string) string { return name + ".Open.Matte.2160p.AI.Upscaled.WEB-DL.60FPS.AV1-GRP" }
	bluray := func(name string) string { return name + ".1080p.BluRay.x264-SPARKS" }
	w := newFilmWorld(t, []testfakes.Release{
		sized(upscale("Northlight.2024"), 8<<30, 812001), sized(bluray("Northlight.2024"), 7<<30, 812001),
		sized(upscale("Glass.Harbour.2025"), 8<<30, 812002), sized(bluray("Glass.Harbour.2025"), 7<<30, 812002),
	}, nil)
	w.torznab.Hide(map[int]bool{1: true, 3: true}) // only the upscales are out at first
	formatScore(t, w, "Any", "Upscaled", 0)
	formatScore(t, w, "Any", "Interpolated", 0)
	northlight := addWithFile(t, w, 812001, "Any")
	harbour := addWithFile(t, w, 812002, "Any")
	w.torznab.Hide(nil)
	formatScore(t, w, "Any", "Upscaled", -10000)
	formatScore(t, w, "Any", "Interpolated", -10000)
	waitMisfits(t, w, 2)

	search := func(id int64, lower bool) replaceSearch {
		t.Helper()
		var rs replaceSearch
		expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases?replace=true&lower=%v", id, lower), nil, &rs), http.StatusOK)
		return rs
	}
	grab := func(id int64, shown replaceSearch, lower bool) (int, any) {
		t.Helper()
		guid, idx, _ := shown.pick()
		var problem map[string]any
		resp := w.c.do("POST", fmt.Sprintf("/api/v1/films/%d/releases/grab", id),
			map[string]any{"guid": guid, "indexerId": idx, "replace": true, "lower": lower}, &problem)
		return resp.StatusCode, problem["detail"]
	}

	// Northlight: the switch on shows the BluRay; Search again runs both
	// searches, and the switch-off one ends last.
	shown := search(northlight, true)
	if _, _, title := shown.pick(); title != bluray("Northlight.2024") || !shown.Replace.Lower {
		t.Fatalf("setup: with the switch on the dialog shows %q (%+v)", title, shown.Replace)
	}
	shown = search(northlight, true)
	off := search(northlight, false)
	if _, _, title := off.pick(); title != "" {
		t.Fatalf("setup: with the switch off the dialog offers %q", title)
	}
	// Picked from the switch-off answer, the BluRay is refused: that search
	// held it back as lower than the file.
	if status, why := grab(northlight, shown, false); status != http.StatusUnprocessableEntity {
		t.Errorf("the BluRay, as picked with the switch off: %d %v, want 422", status, why)
	}
	if status, why := grab(northlight, shown, true); status != http.StatusCreated {
		t.Errorf("the BluRay the dialog showed with the switch on, after the switch-off search ended last: %d %v", status, why)
	}

	// Glass Harbour: both searches at once, ending in either order.
	var answers [2]replaceSearch
	var errs [2]error
	var wg sync.WaitGroup
	for i, lower := range []bool{false, true} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := w.c.http.Get(w.h.srv.URL + fmt.Sprintf("/api/v1/films/%d/releases?replace=true&lower=%v", harbour, lower))
			if err != nil {
				errs[i] = err
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				errs[i] = fmt.Errorf("the search with lower=%v answered %d", lower, resp.StatusCode)
				return
			}
			errs[i] = json.NewDecoder(resp.Body).Decode(&answers[i])
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	on := answers[1]
	if _, _, title := on.pick(); title != bluray("Glass.Harbour.2025") {
		t.Fatalf("setup: with the switch on the dialog shows %q", title)
	}
	if status, why := grab(harbour, on, true); status != http.StatusCreated {
		t.Errorf("the BluRay the dialog showed, after both searches ran at once: %d %v", status, why)
	}
}

// Replace on S01E01, cancelled while it searches, then Replace on S01E02:
// S01E01's search ends after S01E02's. A series' episodes each keep their
// own replace search, and the grab names the episode its copy was picked
// for, so S01E02's copy is grabbed: with one search kept a series, S01E01's
// answer had taken its place, and the grab was told to search again.
func TestEachEpisodeKeepsItsOwnReplaceSearch(t *testing.T) {
	t.Parallel()
	e1, e2 := "Undertow.S01E01.1080p.WEB-DL.DDP5.1.H.264-GRP", "Undertow.S01E02.1080p.WEB-DL.DDP5.1.H.264-GRP"
	e1fit, e2fit := "Undertow.S01E01.1080p.WEB-DL.DDP5.1.H.264-NTb", "Undertow.S01E02.1080p.WEB-DL.DDP5.1.H.264-NTb"
	rel := func(title string, size int64) testfakes.Release {
		return testfakes.Release{Title: title, Size: size, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001,
			Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: size}}}
	}
	w := newSeriesWorld(t, []testfakes.Release{rel(e1, 20<<30), rel(e2, 20<<30), rel(e1fit, 1<<30), rel(e2fit, 1<<30)})
	w.torznab.Hide(map[int]bool{2: true, 3: true})
	tvMax(t, w, "WEBDL-1080p", 0) // no limit while they come in
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["Any"], "search": true})
	id := sr["id"].(float64)
	waitFor(t, "S01E01 and S01E02 imported", 30*time.Second, func() bool {
		eps := w.episodes(t, id)
		return eps["S01E01"]["state"] == "ondisk" && eps["S01E02"]["state"] == "ondisk"
	})
	tvMax(t, w, "WEBDL-1080p", 130)
	var ep1, ep2 map[string]any
	waitFor(t, "both files flagged", 15*time.Second, func() bool {
		eps := w.episodes(t, id)
		ep1, ep2 = eps["S01E01"], eps["S01E02"]
		f1, _ := ep1["file"].(map[string]any)
		f2, _ := ep2["file"].(map[string]any)
		return f1 != nil && f1["fit"] != nil && f2 != nil && f2["fit"] != nil
	})
	w.torznab.Hide(nil)
	search := func(ep map[string]any) replaceSearch {
		t.Helper()
		var rs replaceSearch
		expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/series/%s/releases?episodeId=%s&replace=true&lower=false", jsonNum(id), jsonNum(ep["id"].(float64))), nil, &rs), http.StatusOK)
		return rs
	}
	shown := search(ep2) // S01E02's dialog
	_ = search(ep1)      // S01E01's search, ending last
	guid, idx, title := shown.pick()
	if title != e2fit {
		t.Fatalf("setup: S01E02's dialog shows %q", title)
	}
	grab := func(episode map[string]any) (int, any) {
		t.Helper()
		var problem map[string]any
		resp := w.c.do("POST", fmt.Sprintf("/api/v1/series/%s/releases/grab", jsonNum(id)),
			map[string]any{"guid": guid, "indexerId": idx, "replace": true, "lower": false, "episodeId": episode["id"]}, &problem)
		return resp.StatusCode, problem["detail"]
	}
	// Named as S01E01's, the copy isn't in that search's answer.
	if status, why := grab(ep1); status != http.StatusConflict {
		t.Errorf("S01E02's copy named as S01E01's: %d %v, want 409", status, why)
	}
	if status, why := grab(ep2); status != http.StatusCreated {
		t.Errorf("S01E02's copy, after S01E01's search ended last: %d %v", status, why)
	}
}
