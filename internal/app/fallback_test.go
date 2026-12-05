package app_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestLowerTheBarGrabsTheFallback is F16 end to end: a film HD-1080p has
// waited three weeks for, with only a 720p release about. The release is
// refused until the autopilot lowers the bar; then a search grabs it, and
// the title page says so. The owner can take it back.
func TestLowerTheBarGrabsTheFallback(t *testing.T) {
	release := "Northlight.2024.720p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{{Title: release, Size: 5 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001}}, nil)
	t.Parallel()
	ctx := context.Background()
	hd := w.profiles["HD-1080p"]

	// The profile offers its suggested fallback.
	var prof map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/profiles/%d", hd), nil, &prof), http.StatusOK)
	fb, _ := prof["fallback"].(map[string]any)
	if fb == nil || fb["suggested"] != true || fb["afterDays"] != float64(14) || fb["minSeeders"] != float64(5) || len(fb["allow"].([]any)) != 4 {
		t.Fatalf("HD-1080p's fallback = %v", prof["fallback"])
	}

	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": hd, "monitored": true, "search": false}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	// The release is refused for now.
	var rel map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases", id), nil, &rel), http.StatusOK)
	ds := rel["decisions"].([]any)
	if len(ds) != 1 || ds[0].(map[string]any)["fallback"] != nil {
		t.Fatalf("releases before = %v", ds)
	}
	// Three weeks in the library.
	if _, err := w.h.app.DB.SQL.Exec(`UPDATE films SET added_at = ? WHERE id = ?`, time.Now().AddDate(0, 0, -21).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}

	w.h.app.Autopilot.LowerTheBar(ctx)
	waitFor(t, "the 720p grab", 20*time.Second, func() bool {
		rows, _ := w.h.app.DB.Q.ListActiveDownloads(ctx)
		return len(rows) == 1 && rows[0].Title == release
	})

	var tf map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/fallback/film/%d", id), nil, &tf), http.StatusOK)
	if tf["state"] != "on" || tf["by"] != "autopilot" || tf["lower"] != "720p, or 5+ seeders" || tf["afterDays"] != float64(14) {
		t.Errorf("fallback = %v", tf)
	}
	var detail map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &detail), http.StatusOK)
	if f, _ := detail["fallback"].(map[string]any); f == nil || f["state"] != "on" {
		t.Errorf("film detail's fallback = %v", detail["fallback"])
	}
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases", id), nil, &rel), http.StatusOK)
	if d := rel["decisions"].([]any)[0].(map[string]any); d["fallback"] != true {
		t.Errorf("the release isn't marked as the fallback's: %v", d)
	}
	var log map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=fallback", nil, &log), http.StatusOK)
	if es := log["entries"].([]any); len(es) != 1 || es[0].(map[string]any)["action"] != "lowered" {
		t.Errorf("log = %v", log)
	}

	// The owner takes it back: only what the profile takes.
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/fallback/film/%d", id), map[string]any{"on": false}, &tf), http.StatusOK)
	if tf["state"] != "off" || tf["by"] != "owner" {
		t.Errorf("after the owner's no = %v", tf)
	}
	expect(t, w.c.do("PUT", "/api/v1/fallback/film/999999", map[string]any{"on": true}, nil), http.StatusNotFound)

	// A profile with nothing lower to take can't lower the bar.
	prof["fallback"] = map[string]any{"allow": []int{}, "afterDays": 14, "minSeeders": 0}
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%d", hd), prof, &prof), http.StatusOK)
	if f := prof["fallback"].(map[string]any); f["suggested"] != nil && f["suggested"] != false {
		t.Errorf("an owner's fallback reads back as suggested: %v", f)
	}
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/fallback/film/%d", id), map[string]any{"on": true}, nil), http.StatusUnprocessableEntity)
	prof["fallback"] = map[string]any{"allow": []int{}, "afterDays": 0, "minSeeders": 3}
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%d", hd), prof, nil), http.StatusUnprocessableEntity)

	// Save disk space: 2 TB free, nothing applies.
	var stages []map[string]any
	expect(t, w.c.do("GET", "/api/v1/autopilot/disk", nil, &stages), http.StatusOK)
	if len(stages) != 3 || stages[0]["stage"] != "none" || stages[0]["floorGb"] != float64(100) {
		t.Errorf("disk stages = %v", stages)
	}
}

// A profile with upgrades off has no fallback (item 157 D-6): Lower the bar
// isn't offered on its titles' pages, the owner's switch is refused in
// plain words, and a title already lowered takes nothing lower.
func TestLowerTheBarIsntOfferedWhereUpgradesAreOff(t *testing.T) {
	release := "Northlight.2024.720p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{{Title: release, Size: 5 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001}}, nil)
	t.Parallel()
	hd := w.profiles["HD-1080p"]
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": hd, "monitored": true, "search": false}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	// Lowered while upgrades were on; then the owner turns them off.
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/fallback/film/%d", id), map[string]any{"on": true}, nil), http.StatusOK)
	var prof map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/profiles/%d", hd), nil, &prof), http.StatusOK)
	prof["upgradeAllowed"] = false
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%d", hd), prof, nil), http.StatusOK)

	var tf map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/fallback/film/%d", id), nil, &tf), http.StatusOK)
	if tf["lower"] != "" || tf["state"] != "" {
		t.Errorf("the title page offers to lower the bar: %v", tf)
	}
	var p map[string]any
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/fallback/film/%d", id), map[string]any{"on": true}, &p), http.StatusUnprocessableEntity)
	if p["title"] != "Upgrades are off" {
		t.Errorf("the refusal: %v", p)
	}
	var rel map[string]any
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases", id), nil, &rel), http.StatusOK)
	for _, d := range rel["decisions"].([]any) {
		if d := d.(map[string]any); d["fallback"] != nil || d["accepted"] == true {
			t.Errorf("the 720p is taken in a profile with upgrades off: %v", d)
		}
	}
}
