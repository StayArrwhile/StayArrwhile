package app_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// scoreFormat adds a format matching release names by re, and gives it
// score in profile name, as a person does on the Formats and Profiles
// screens (or an upgrade does to existing profiles).
func scoreFormat(t *testing.T, w *filmWorld, profile, name, re string, score int) {
	t.Helper()
	var f map[string]any
	expect(t, w.c.do("POST", "/api/v1/custom-formats", map[string]any{
		"id": 0, "name": name, "includeCustomFormatWhenRenaming": false,
		"specifications": []map[string]any{{"name": name, "implementation": "ReleaseTitleSpecification",
			"negate": false, "required": false, "value": re}},
	}, &f), http.StatusCreated)
	var profiles []map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles", nil, &profiles), http.StatusOK)
	for _, p := range profiles {
		if p["name"] != profile {
			continue
		}
		scores, _ := p["formatScores"].(map[string]any)
		if scores == nil {
			scores = map[string]any{}
		}
		scores[fmt.Sprint(f["id"])] = score
		p["formatScores"] = scores
		expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/profiles/%v", p["id"]), p, nil), http.StatusOK)
		return
	}
	t.Fatalf("no profile %q", profile)
}

// TestAProfileEditedWhileDownloadingRemovesNothing is upgrade day: v0.4.5
// adds formats scored -10000 to existing profiles, and every download in
// the queue then has a size its client reports for the first time. A
// download the new format turns down is the profile's change, not the
// size's: the size check leaves it (the import judges it), where it was
// removed with its data, "8.6 GB, not the 8.6 GB the indexer showed".
func TestAProfileEditedWhileDownloadingRemovesNothing(t *testing.T) {
	t.Parallel()
	rel := testfakes.Release{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 8 << 30, Age: 48 * time.Hour, Seeders: 90, TMDbID: 812001}
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	// Still fetching its metadata, the download has no size yet.
	w.qbit.Stick(rel.Title, testfakes.Stuck{State: "metaDL"})
	addSpaceSaverFilm(t, w)
	waitFor(t, "the grab", 15*time.Second, func() bool { return len(w.qbit.Added()) == 1 })
	scoreFormat(t, w, "HD Space Saver", "No GRP", `-GRP\b`, -10000)
	w.qbit.Unstick(rel.Title)
	st, blocked := downloadOutcome(t, w, rel.Title)
	if st == "failed" || len(removedWithData(w.qbit)) != 0 {
		t.Fatalf("a download in flight when the profile changed was %s (removed %v): %s", st, removedWithData(w.qbit), blocked)
	}
	var log sizeLog
	expect(t, w.c.do("GET", "/api/v1/autopilot/log?area=size", nil, &log), http.StatusOK)
	if len(log.Entries) != 0 {
		t.Fatalf("the size check acted on a profile's change: %+v", log.Entries)
	}
}
