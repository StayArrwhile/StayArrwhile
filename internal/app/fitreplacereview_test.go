package app_test

// The Replace dialog against what a review found it got wrong: each test
// failed before its fix.

import (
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
