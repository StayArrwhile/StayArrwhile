package app_test

import (
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// A word of a title isn't a proper or a repack ("The Proper Film", an
// episode called "A Proper Send Off"): the engine reads such a release as
// version 1. The release review found the import still read the file's
// name whole, so the file was recorded (and named) as a proper, and no
// copy of its quality could replace it after: every one reads version 1,
// and an older revision never replaces a proper. Found on disk recorded
// such files the same way. A file is recorded as the engine reads the
// release it came from; a real PROPER or REPACK after the title still
// counts.

// fileRevision is the revision recorded for a title's file whose path
// holds part ("" for a film's one file).
func fileRevision(t *testing.T, w *filmWorld, kind string, itemID int64, part string) (version int, repack bool, path string) {
	t.Helper()
	q := `SELECT revision_version, is_repack, path FROM media_files WHERE kind = ? AND item_id = ? AND path LIKE ?`
	var r int
	if err := w.h.app.DB.SQL.QueryRow(q, kind, itemID, "%"+part+"%").Scan(&version, &r, &path); err != nil {
		t.Fatalf("the %s file %s: %v", kind, part, err)
	}
	return version, r != 0, path
}

func TestImportRecordsAFilmTitleWordAsTheGrabReadIt(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{
		{Title: "The.Proper.Film.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812901},
		{Title: "The.Rerip.Years.2019.RERIP.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 6 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812902},
	}, nil)
	w.tmdb.AddFilm(testfakes.Film{ID: 812901, IMDb: "tt9129010", Title: "The Proper Film", Year: 2024, Runtime: 112, Language: "en",
		Overview: "Invented.", Digital: "2024-06-04", Status: "Released", Quiet: true})
	w.tmdb.AddFilm(testfakes.Film{ID: 812902, IMDb: "tt9129020", Title: "The Rerip Years", Year: 2019, Runtime: 104, Language: "en",
		Overview: "Invented.", Digital: "2019-06-04", Status: "Released", Quiet: true})
	for _, c := range []struct {
		tmdb    int
		version int
		repack  bool
	}{
		{812901, 1, false}, // the title's word
		{812902, 2, true},  // the title's word, then a real RERIP
	} {
		var film map[string]any
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": c.tmdb, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
		id := film["id"].(float64)
		waitFor(t, "the film on disk", 20*time.Second, func() bool {
			w.c.do("GET", "/api/v1/films/"+jsonNum(id), nil, &film)
			return film["state"] == "ondisk"
		})
		v, repack, path := fileRevision(t, w, "film", int64(id), "")
		if v != c.version || repack != c.repack {
			t.Errorf("%s: recorded as version %d (repack %v), want %d (repack %v)", filepath.Base(path), v, repack, c.version, c.repack)
		}
	}
}

func TestImportRecordsAnEpisodeTitleWordAsTheGrabReadIt(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: "Undertow.S01E02.A.Proper.Send.Off.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 2 << 30, Age: 200 * time.Hour, Seeders: 50, TVDbID: 401001},
		{Title: "Undertow.S01E03.The.Proper.Way.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP", Size: 2 << 30, Age: 200 * time.Hour, Seeders: 50, TVDbID: 401001},
	})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "profileId": w.profiles["Any"]})
	sid := int64(sr["id"].(float64))
	w.runJob(t, "missing_search")
	waitFor(t, "both episodes imported", 30*time.Second, func() bool {
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM episodes WHERE series_id = ? AND season_number = 1 AND episode_number IN (2, 3) AND file_id IS NOT NULL`, sid).Scan(&n)
		return n == 2
	})
	for ep, want := range map[string]struct {
		version int
		repack  bool
	}{"S01E02": {1, false}, "S01E03": {2, true}} {
		if v, repack, path := fileRevision(t, w.filmWorld, "episode", sid, ep); v != want.version || repack != want.repack {
			t.Errorf("%s: recorded as version %d (repack %v), want %d (repack %v)", filepath.Base(path), v, repack, want.version, want.repack)
		}
	}
}

func TestFoundOnDiskReadsATitleWordAsTheEngineDoes(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, nil)
	w.tmdb.AddFilm(testfakes.Film{ID: 812901, IMDb: "tt9129010", Title: "The Proper Film", Year: 2024, Runtime: 112, Language: "en",
		Overview: "Invented.", Digital: "2024-06-04", Status: "Released", Quiet: true})
	writeFile(t, filepath.Join(w.media, "films", "The Proper Film (2024)", "The.Proper.Film.2024.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv"), 4096)
	show := filepath.Join(w.media, "tv", "Undertow (2025)", "Season 01")
	writeFile(t, filepath.Join(show, "Undertow.S01E02.A.Proper.Send.Off.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv"), 4096)
	writeFile(t, filepath.Join(show, "Undertow - S01E03 - The Proper Way [WEBDL-1080p].mkv"), 4096)
	writeFile(t, filepath.Join(show, "Undertow - S01E04 - The Proper Way [WEBDL-1080p Proper].mkv"), 4096)
	w.runJob(t, "disk_scan")
	var fl foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if len(fl.Items) != 2 {
		t.Fatalf("found: %+v", fl.Items)
	}
	for _, it := range fl.Items {
		var added map[string]any
		expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(it.ID))+"/add", map[string]any{"profileId": w.profiles["Any"]}, &added), http.StatusOK)
		id := int64(added["id"].(float64))
		if added["kind"] == "film" {
			if v, _, path := fileRevision(t, w.filmWorld, "film", id, ""); v != 1 {
				t.Errorf("%s: recorded as version %d, want 1", filepath.Base(path), v)
			}
			continue
		}
		for ep, want := range map[string]int{"S01E02": 1, "S01E03": 1, "S01E04": 2} {
			if v, _, path := fileRevision(t, w.filmWorld, "episode", id, ep); v != want {
				t.Errorf("%s: recorded as version %d, want %d", filepath.Base(path), v, want)
			}
		}
	}
}
