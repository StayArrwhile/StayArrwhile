package app_test

import (
	"fmt"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestImportKeepsTheGrabbedSourceOverAGuess is audit R1-4 (field notes
// item 125): a Bluray-1080p release whose video has a scene file name
// ("sparks-northlight-1080p.mkv") was recorded as WEBDL-1080p, the source
// the .mkv extension suggests, so the film read as below its cutoff and
// was grabbed again. A source the file name only guesses no longer
// overrides the grabbed release's.
func TestImportKeepsTheGrabbedSourceOverAGuess(t *testing.T) {
	t.Parallel()
	rel := northlightReleases[0] // Northlight.2024.1080p.BluRay.x264-SPARKS
	rel.Files = []testfakes.TorrentFile{{Path: "sparks-northlight-1080p.mkv", Size: 2 << 20}}
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	if f, _ := film["file"].(map[string]any); f == nil || f["quality"] != "Bluray-1080p" {
		t.Fatalf("recorded as %v, want the grabbed Bluray-1080p", film["file"])
	}
}

// TestImportTrustsTheIndexersID is audit R3-6 (field notes item 127): a
// release the grab matched by the indexer's TMDB id (its name says 2023,
// TMDB says 2024) was blocked at import, "doesn't look like this film",
// and waited in Needs you. The import now trusts the id as the grab did.
func TestImportTrustsTheIndexersID(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, []testfakes.Release{{Title: "Northlight.2023.1080p.BluRay.x264-SPARKS", Size: 12 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001}}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	var status, blocked string
	waitFor(t, "the import", 15*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status, blocked_json FROM downloads`).Scan(&status, &blocked)
		return status == "imported" || status == "blocked"
	})
	if status != "imported" {
		t.Fatalf("grabbed on the indexer's TMDB id, then the import was %s: %s", status, blocked)
	}
	w.c.do("GET", "/api/v1/films/"+id, nil, &film)
	if film["state"] != "ondisk" {
		t.Fatalf("film state %v", film["state"])
	}
}

// Q-2 (item 158, v0.4.4) is where R1-4's fix missed: a video named for the
// film ("Northlight.2024.1080p.mkv") parses as the title, so the import
// kept its guessed source, HDTV-1080p, below the grabbed Bluray-1080p and
// below the cutoff, and the upgrade search grabbed it again. Class: every
// import that records a file's quality while a better reading is at hand;
// parser.TestFileQuality covers the readings, these the paths: a film's
// import, a season pack's, and Found on disk's film and series folders.
func TestImportTakesTheGrabbedSourceWhenTheVideoIsNamedForTheFilm(t *testing.T) {
	t.Parallel()
	rel := northlightReleases[0] // Northlight.2024.1080p.BluRay.x264-SPARKS
	rel.Files = []testfakes.TorrentFile{{Path: "Northlight.2024.1080p.mkv", Size: 2 << 20}}
	w := newFilmWorld(t, []testfakes.Release{rel}, nil)
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := jsonNum(film["id"].(float64))
	waitFor(t, "the film on disk", 15*time.Second, func() bool {
		w.c.do("GET", "/api/v1/films/"+id, nil, &film)
		return film["state"] == "ondisk"
	})
	if f, _ := film["file"].(map[string]any); f == nil || f["quality"] != "Bluray-1080p" {
		t.Fatalf("grabbed %s, recorded as %v, want the grabbed Bluray-1080p", rel.Title, film["file"])
	}
}

func TestASeasonPackKeepsTheGrabbedSource(t *testing.T) {
	t.Parallel()
	var files []testfakes.TorrentFile
	for ep := 1; ep <= 6; ep++ {
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.mkv", ep), Size: 2 << 20})
	}
	w := newSeriesWorld(t, []testfakes.Release{{Title: "Undertow.S01.1080p.BluRay.x264-GRP", Size: 12 << 30, Age: 200 * time.Hour, Seeders: 50,
		TVDbID: 401001, Files: files}})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "profileId": w.profiles["Any"]})
	sid := int64(sr["id"].(float64))
	w.runJob(t, "missing_search")
	db := w.h.app.DB.SQL
	waitFor(t, "the pack imported", 30*time.Second, func() bool {
		var n int
		_ = db.QueryRow(`SELECT count(*) FROM episodes WHERE series_id = ? AND season_number = 1 AND file_id IS NOT NULL`, sid).Scan(&n)
		return n == 6
	})
	rows, err := db.Query(`SELECT mf.path, mf.quality_id FROM media_files mf WHERE mf.kind = 'episode' AND mf.item_id = ?`, sid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var q int
		if err := rows.Scan(&p, &q); err != nil {
			t.Fatal(err)
		}
		if q != quality.Bluray1080p.ID {
			t.Errorf("%s: quality %d, want the grabbed Bluray-1080p (%d)", p, q, quality.Bluray1080p.ID)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func TestFoundOnDiskTakesTheFolderSourceOverAGuess(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	writeFile(t, filepath.Join(w.media, "films", "Northlight (2024) [Bluray-1080p]", "Northlight.2024.1080p.mkv"), 4096)
	runJob(t, w.c, "disk_scan")
	var fl foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if len(fl.Items) != 1 {
		t.Fatalf("found: %+v", fl.Items)
	}
	var added map[string]any
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(fl.Items[0].ID))+"/add", map[string]any{"profileId": w.profiles["Any"]}, &added), http.StatusOK)
	var film map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(added["id"].(float64)), nil, &film), http.StatusOK)
	if f, _ := film["file"].(map[string]any); f == nil || f["quality"] != "Bluray-1080p" {
		t.Fatalf("recorded as %v, want its folder's Bluray-1080p", film["file"])
	}
}
