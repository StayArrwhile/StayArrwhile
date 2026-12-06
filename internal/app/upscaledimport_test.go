package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// formatScore sets a custom format's score in a profile, as the Profiles
// screen saves it.
func formatScore(t *testing.T, w *filmWorld, profile, format string, score int) {
	t.Helper()
	var formats []map[string]any
	expect(t, w.c.do("GET", "/api/v1/custom-formats", nil, &formats), http.StatusOK)
	id := ""
	for _, f := range formats {
		if f["name"] == format {
			id = fmt.Sprint(f["id"])
		}
	}
	if id == "" {
		t.Fatalf("no format %q in %v", format, formats)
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

// An AI upscale grabbed before the upgrade to v0.4.5, when nothing scored
// it down, is still downloading when the upgrade gives the profile the
// Upscaled format at -10000. When it finishes, the import's fit check
// scores it as the profile stands now and holds it, with the format named:
// it doesn't go in over the true WEB-DL 1080p the film already has.
func TestAnUpscaleGrabbedBeforeTheUpgradeIsHeldAtImport(t *testing.T) {
	t.Parallel()
	const (
		web     = "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-FLUX"
		upscale = "Northlight.2024.2160p.AI.Upscaled.WEB-DL.DDP5.1.H.265-GRP"
	)
	w := newFilmWorld(t, []testfakes.Release{
		{Title: web, Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: upscale, Size: 15 << 30, Age: 48 * time.Hour, Seeders: 90, TMDbID: 812001},
	}, nil)

	// The true WEB-DL 1080p is the film's file, under HD-1080p.
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	waitFor(t, "the WEB-DL imported", 30*time.Second, func() bool {
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film)
		return film["state"] == "ondisk"
	})

	// Before the upgrade: UHD-2160p doesn't score upscales, and the film
	// moves to it; the upscale is grabbed and is still downloading.
	formatScore(t, w, "UHD-2160p", "Upscaled", 0)
	w.qbit.Stick(upscale, testfakes.Stuck{State: "downloading", Seeds: 20, Speed: 1 << 20})
	expect(t, w.c.do("PUT", fmt.Sprintf("/api/v1/films/%d", id), map[string]any{
		"monitored": true, "profileId": w.profiles["UHD-2160p"], "minimumAvailability": "released"}, nil), http.StatusOK)
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/films/%d/search", id), nil, nil), http.StatusAccepted)
	var q struct {
		Items []struct {
			ID      int64
			Title   string
			Status  string
			Blocked *struct{ Code, Title, Detail string }
		}
	}
	waitFor(t, "the upscale downloading", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Title == upscale
	})

	// The upgrade scores Upscaled -10000; then the download finishes.
	formatScore(t, w, "UHD-2160p", "Upscaled", -10000)
	w.qbit.Unstick(upscale)
	waitFor(t, "the upscale's import held", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/queue", nil, &q)
		return len(q.Items) == 1 && q.Items[0].Status == "blocked"
	})
	b := q.Items[0].Blocked
	if b == nil || b.Code != "doesnt_fit" || !strings.Contains(b.Detail, "“Upscaled” format scores it -10000") {
		t.Fatalf("held = %+v", b)
	}
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film), http.StatusOK)
	file, _ := film["file"].(map[string]any)
	if file == nil || !strings.Contains(fmt.Sprint(file["path"], file["sceneName"], file["fileName"]), "1080p") {
		t.Fatalf("the true file was replaced: %v", file)
	}
}
