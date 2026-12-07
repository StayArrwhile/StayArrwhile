package app_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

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
