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

// TestAGrabByHandOverTheSizeFormatCoversThatSize: the owner grabs by hand a
// release HD Space Saver turns down for its size format at the 12 GB its
// page shows ("Size: over 10 GB", -10000). Its torrent holds 44.4 GB, 3.7
// times what they took: it went into the library, neither stopped while it
// downloaded nor held at the import.
func TestAGrabByHandOverTheSizeFormatCoversThatSize(t *testing.T) {
	t.Parallel()
	title := "Northlight.2024.1080p.BluRay.x264-HUGE"
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 12_000_000_000, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 44_400_000_000}}}}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": false}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var res struct {
		Decisions []struct {
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", "/api/v1/films/"+id+"/releases", nil, &res), http.StatusOK)
	if len(res.Decisions) != 1 || len(res.Decisions[0].Rejections) != 1 || res.Decisions[0].Rejections[0].Code != "cf_score_below_min" {
		t.Fatalf("decisions = %+v, want the release refused for its score at 12 GB", res.Decisions)
	}
	expect(t, w.c.do("POST", "/api/v1/films/"+id+"/releases/grab", map[string]any{"guid": w.torznab.URL + "/details/0"}, nil), http.StatusCreated)
	st, blocked := downloadOutcome(t, w, title)
	var size int64
	_ = w.h.app.DB.SQL.QueryRow(`SELECT size FROM downloads WHERE title = ?`, title).Scan(&size)
	if st == "imported" {
		t.Errorf("taken by hand at 12 GB, really %d bytes: the download was %s, want it stopped (failed) or held (blocked) %s", size, st, blocked)
	}
}
