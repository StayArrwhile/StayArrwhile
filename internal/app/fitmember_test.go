package app_test

// Whether files fit their profile is the owner's and admins' business:
// the household sees none of it, as it sees no scores.

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// A household member is kept from a file's score, release name and path
// (householdFilm), and so from the fit reasons, which name the score, the
// custom formats and the profile: they read them, and could list the films
// that don't fit.
func TestAMemberDoesntSeeWhyAFileDoesntFit(t *testing.T) {
	title := "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP"
	w := newFilmWorld(t, []testfakes.Release{{Title: title, Size: 12 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
		Files: []testfakes.TorrentFile{{Path: title + ".mkv", Size: 12 << 30}}}}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	var page filmPage
	waitFor(t, "the film imported", 30*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films?state=ondisk", nil, &page)
		return page.Total == 1
	})
	sizeFormatScore(t, w, "HD-1080p", -10000)
	waitFor(t, "the check to flag it", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films?fit=misfit", nil, &page)
		return page.Total == 1
	})

	sam, samID := invite(t, w.h, w.c, "Sam", "member")
	// The owner lets Sam open Films (Settings · Users), as a household does.
	expect(t, w.c.do("PATCH", fmt.Sprintf("/api/v1/users/%d", samID), map[string]any{"pages": []string{"discover", "requests", "overview", "films"}}, nil), http.StatusOK)
	var seen map[string]any
	expect(t, sam.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &seen), http.StatusOK)
	file, _ := seen["file"].(map[string]any)
	if file == nil {
		t.Fatalf("the member sees no file: %v", seen)
	}
	if file["cfScore"] != float64(0) || file["sceneName"] != "" {
		t.Fatalf("setup: the member's view isn't the household's: %v", file)
	}
	if fit, ok := file["fit"].(map[string]any); ok {
		t.Errorf("a member reads why the file doesn't fit (score, formats, profile): %s", reasonTexts(fit))
	}
	// The filter is the owner's and admins': for a member it filters nothing,
	// and no row or count says which films don't fit.
	var theirs filmPage
	expect(t, sam.do("GET", "/api/v1/films?fit=misfit", nil, &theirs), http.StatusOK)
	if theirs.Misfits != 0 {
		t.Errorf("a member is told how many films don't fit: %d", theirs.Misfits)
	}
	for _, it := range theirs.Items {
		if it.Misfit {
			t.Errorf("a member's list marks %q as not fitting", it.Title)
		}
	}
	// Nor does the search (Ctrl K), which finds the same films.
	var found struct {
		Library []struct {
			Title  string `json:"title"`
			Misfit bool   `json:"misfit"`
		} `json:"library"`
	}
	expect(t, sam.do("GET", "/api/v1/search?q=Northlight", nil, &found), http.StatusOK)
	if len(found.Library) != 1 {
		t.Fatalf("setup: the member's search finds %v", found.Library)
	}
	if found.Library[0].Misfit {
		t.Errorf("a member's search marks %q as not fitting", found.Library[0].Title)
	}
}
