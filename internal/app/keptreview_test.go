package app_test

// A file a person keeps as it is, against what the v0.4.5 release review
// found it got wrong: each test failed before its fix.

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// allSettled waits until no download is on its way or being imported.
func allSettled(t *testing.T, w *filmWorld) {
	t.Helper()
	waitFor(t, "every download settled", 30*time.Second, func() bool {
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT COUNT(*) FROM downloads WHERE status NOT IN ('imported', 'blocked', 'failed', 'removed')`).Scan(&n)
		return n == 0
	})
}

// downloadStates lists every download as "title=status; ".
func downloadStates(t *testing.T, w *filmWorld) string {
	t.Helper()
	rows, err := w.h.app.DB.SQL.Query(`SELECT title, status FROM downloads ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := ""
	for rows.Next() {
		var title, status string
		_ = rows.Scan(&title, &status)
		out += title + "=" + status + "; "
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// Files added from Found on disk are the owner's, and kept as they are: a
// film's were, a series' weren't (its found row's kind is "tv", and only
// "film" or "series" was kept).
func TestASeriesAddedFromFoundOnDiskIsKeptAsAFilmIs(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, nil)
	show := filepath.Join(w.media, "tv", "Undertow (2025)")
	writeFile(t, filepath.Join(show, "Season 02", "Undertow - S02E03 - Salt in the Wiring [WEBDL-1080p].mkv"), 4096)
	writeFile(t, filepath.Join(show, "Season 02", "Undertow.S02E04.1080p.WEB-DL.mkv"), 4096)
	writeFile(t, filepath.Join(w.media, "films", "Glass Harbour (2025)", "Glass.Harbour.2025.1080p.BluRay.x264-GRP.mkv"), 4096)
	w.runJob(t, "disk_scan")
	var fl foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if len(fl.Items) != 2 {
		t.Fatalf("found: %+v", fl)
	}
	for _, it := range fl.Items {
		var added map[string]any
		expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(it.ID))+"/add", map[string]any{}, &added), http.StatusOK)
	}
	d := w.h.app.DB
	kept := func(kind string) (files, kept int) {
		return countRows(t, d, `SELECT COUNT(*) FROM media_files WHERE kind = ?`, kind),
			countRows(t, d, `SELECT COUNT(*) FROM misfit_files mi JOIN media_files mf ON mf.id = mi.file_id WHERE mf.kind = ? AND mi.kept = 1`, kind)
	}
	if files, n := kept("film"); files != 1 || n != 1 {
		t.Errorf("setup: the film's file added from Found on disk: %d files, %d kept", files, n)
	}
	if files, n := kept("episode"); files != 2 || n != files {
		t.Errorf("a series added from Found on disk: %d episode files, %d kept (want all kept, as the film's is)", files, n)
	}
}

// keptFilm is a film whose 42.4 GB file breaks "Size: over 10 GB" (-10000),
// kept with Keep this file, and an 8 GiB copy of the same quality that the
// indexer offers once the film is kept.
func keptFilm(t *testing.T) (w *filmWorld, id int64, big, small string) {
	t.Helper()
	big, small = "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w = newFilmWorld(t, []testfakes.Release{sized(big, 42_390_678_232, 812001), sized(small, 8<<30, 812001)}, nil)
	w.torznab.Hide(map[int]bool{1: true})
	id = addWithFile(t, w, 812001, "HD-1080p")
	sizeFormatScore(t, w, "HD-1080p", -10000)
	waitMisfits(t, w, 1)
	var kept struct{ Changed int }
	expect(t, w.c.do("POST", "/api/v1/fit/keep", map[string]any{"kind": "film", "id": id, "kept": true}, &kept), http.StatusOK)
	if file, fit := fileFitOf(t, w, id); kept.Changed != 1 || fit == nil || fit["kept"] != true || file["sceneName"] != big {
		t.Fatalf("setup: keep changed %d, file %v", kept.Changed, file)
	}
	w.torznab.Hide(map[int]bool{0: true}) // the copy that fits is out now
	return w, id, big, small
}

// Keep this file on a file that breaks a -10000 format: the ordinary upgrade
// search (and RSS) found it under the cutoff score and took any same-quality
// copy scoring 0 as an upgrade, and its import sent the kept file to the
// recycle bin. Kept means never replaced but by a person's Replace.
func TestAKeptFilmIsntReplacedByTheUpgradeSearchOrRSS(t *testing.T) {
	t.Parallel()
	w, id, big, _ := keptFilm(t)
	job := runJob(t, w.c, "upgrade_search")
	t.Logf("upgrade search: %v", job["message"])
	runJob(t, w.c, "rss_sync")
	allSettled(t, w)
	if file, fit := fileFitOf(t, w, id); file["sceneName"] != big {
		t.Fatalf("the file the owner chose to keep was replaced with %v (downloads: %s; fit %v)", file["sceneName"], downloadStates(t, w), fit)
	}
	if got := w.qbit.Added(); len(got) != 1 {
		t.Errorf("grabs over the kept file: %v", got)
	}
	// The engine says why, in the film's own search.
	var res struct {
		Decisions []struct {
			Candidate  struct{ Title string }
			Rejections []struct{ Code, Message string }
		}
	}
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/films/%d/releases", id), nil, &res), http.StatusOK)
	for _, d := range res.Decisions {
		if len(d.Rejections) == 0 {
			t.Errorf("%s is taken over the kept file", d.Candidate.Title)
		}
	}
}

// Import anyway on the doesn't-fit card ("Import anyway keeps it as it is"),
// then the ordinary upgrade search: it replaced the file the owner took.
func TestAFileImportedAnywayIsntReplacedByTheUpgradeSearch(t *testing.T) {
	t.Parallel()
	big, small := "Northlight.2024.1080p.BluRay.x264-GRP", "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{
		{Title: big, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001,
			Files: []testfakes.TorrentFile{{Path: big + ".mkv", Size: 42 << 30}}},
		sized(small, 8<<30, 812001)}, nil)
	w.torznab.Hide(map[int]bool{1: true})
	setSizeMode(t, w, "off")
	var film map[string]any
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD Space Saver"], "monitored": true, "search": true}, &film), http.StatusCreated)
	id := int64(film["id"].(float64))
	var dl int64
	var status, code string
	waitFor(t, "a held import", 30*time.Second, func() bool {
		dl, status, code = heldCard(t, w, big)
		return status == "blocked"
	})
	if code != "doesnt_fit" {
		t.Fatalf("setup: held as %q", code)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/queue/%d/resolve", dl), map[string]string{"action": "import_anyway"}, nil), http.StatusAccepted)
	waitFor(t, "the import a person allowed", 20*time.Second, func() bool {
		w.c.do("GET", fmt.Sprintf("/api/v1/films/%d", id), nil, &film)
		return film["state"] == "ondisk"
	})
	if file, fit := fileFitOf(t, w, id); fit == nil || fit["kept"] != true || file["sceneName"] != big {
		t.Fatalf("setup: the file imported anyway: %v", file)
	}
	var score int
	waitFor(t, "the file scored at its real size", 15*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT cf_score FROM media_files WHERE kind = 'film' AND item_id = ?`, id).Scan(&score)
		return score == -10000
	})
	w.torznab.Hide(map[int]bool{0: true}) // the copy that fits is out now
	job := runJob(t, w.c, "upgrade_search")
	t.Logf("upgrade search: %v", job["message"])
	allSettled(t, w)
	if file, fit := fileFitOf(t, w, id); file["sceneName"] != big {
		t.Fatalf("the file taken with Import anyway was replaced with %v (downloads: %s; fit %v)", file["sceneName"], downloadStates(t, w), fit)
	}
}

// keptEpisodeWorld is a season of six whose S01E03 is 20 GiB, kept as it is
// once "Size: over 10 GB" scores -10000, and a 1 GiB copy of S01E03 that
// the indexer offers once it is kept.
func keptEpisodeWorld(t *testing.T) (w *seriesWorld, id float64, e3 map[string]any) {
	t.Helper()
	pack, single := "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP", "Undertow.S01E03.1080p.WEB-DL.DDP5.1.H.264-NTb"
	var files []testfakes.TorrentFile
	for n := 1; n <= 6; n++ {
		size := int64(1 << 30)
		if n == 3 {
			size = 20 << 30
		}
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-GRP.mkv", n), Size: size})
	}
	w = newSeriesWorld(t, []testfakes.Release{
		{Title: pack, Size: 25 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files},
		{Title: single, Size: 1 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001,
			Files: []testfakes.TorrentFile{{Path: single + ".mkv", Size: 1 << 30}}},
	})
	w.torznab.Hide(map[int]bool{1: true})
	tvMax(t, w, "WEBDL-1080p", 0)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["TV HD-1080p"], "search": true})
	id = sr["id"].(float64)
	waitFor(t, "the season imported", 30*time.Second, func() bool {
		eps := w.episodes(t, id)
		for n := 1; n <= 6; n++ {
			if eps[fmt.Sprintf("S01E%02d", n)]["state"] != "ondisk" {
				return false
			}
		}
		return true
	})
	sizeFormatScore(t, w.filmWorld, "TV HD-1080p", -10000)
	waitFor(t, "S01E03 flagged", 15*time.Second, func() bool {
		f, _ := w.episodes(t, id)["S01E03"]["file"].(map[string]any)
		return f != nil && f["fit"] != nil
	})
	e3 = w.episodes(t, id)["S01E03"]
	expect(t, w.c.do("POST", "/api/v1/fit/keep", map[string]any{"kind": "series", "id": int64(id), "episodeIds": []float64{e3["id"].(float64)}, "kept": true}, nil), http.StatusOK)
	e3 = w.episodes(t, id)["S01E03"]
	if fit, _ := e3["file"].(map[string]any)["fit"].(map[string]any); fit == nil || fit["kept"] != true {
		t.Fatalf("setup: S01E03 isn't kept: %v", e3["file"])
	}
	w.torznab.Hide(map[int]bool{0: true}) // the episode's own copy is out now
	return w, id, e3
}

// The same for an episode: Keep this file on S01E03, then the upgrade
// search and RSS.
func TestAKeptEpisodeIsntReplacedByTheUpgradeSearchOrRSS(t *testing.T) {
	t.Parallel()
	w, id, _ := keptEpisodeWorld(t)
	job := w.runJob(t, "upgrade_search")
	t.Logf("upgrade search: %v", job["message"])
	w.runJob(t, "rss_sync")
	allSettled(t, w.filmWorld)
	if f := w.episodes(t, id)["S01E03"]["file"].(map[string]any); f["size"].(float64) != 20<<30 {
		t.Fatalf("the kept S01E03 was replaced: now %v bytes (downloads: %s)", f["size"], downloadStates(t, w.filmWorld))
	}
}

// A kept episode's Replace answered "The file fits its profile now" of a
// file its row says doesn't fit; it says it is kept, as a film's does.
func TestAKeptEpisodesReplaceSaysItIsKept(t *testing.T) {
	t.Parallel()
	w, id, e3 := keptEpisodeWorld(t)
	var problem struct{ Title string }
	url := fmt.Sprintf("/api/v1/series/%s/releases?episodeId=%s&replace=true", jsonNum(id), jsonNum(e3["id"].(float64)))
	expect(t, w.c.do("GET", url, nil, &problem), http.StatusConflict)
	if problem.Title != "You keep this file as it is" {
		t.Errorf("a kept episode's Replace answers %q", problem.Title)
	}
}

// A 2160p .mkv added from Found on disk whose name gives no source: its
// quality is a guess from the extension (WEBDL-2160p), but the library read
// its name without the extension (HDTV-2160p) and counted it as a known
// WEB-DL, so "just below a Bluray-1080p" never reached it.
func TestAGuessed2160pAddedFromFoundOnDiskIsAGuess(t *testing.T) {
	t.Parallel()
	w := newFilmWorld(t, nil, nil)
	writeFile(t, filepath.Join(w.media, "films", "Northlight (2024)", "Northlight.2024.2160p.x265-GRP.mkv"), 4096)
	runJob(t, w.c, "disk_scan")
	var fl foundList
	expect(t, w.c.do("GET", "/api/v1/library/found", nil, &fl), http.StatusOK)
	if len(fl.Items) != 1 {
		t.Fatalf("found: %+v", fl.Items)
	}
	expect(t, w.c.do("POST", "/api/v1/library/found/"+jsonNum(float64(fl.Items[0].ID))+"/add", map[string]any{"profileId": w.profiles["Any"]}, nil), http.StatusOK)
	var qid int64
	var scene, path string
	if err := w.h.app.DB.SQL.QueryRow(`SELECT quality_id, scene_name, path FROM media_files WHERE kind = 'film'`).Scan(&qid, &scene, &path); err != nil {
		t.Fatal(err)
	}
	q, _ := quality.ByID(int(qid))
	if own := parser.ParseQuality(filepath.Base(path)); own.Named() {
		t.Fatalf("setup: %s names its source (%s)", filepath.Base(path), own.Quality.Name)
	}
	profiles, _ := decision.DefaultProfiles()
	var anyP decision.Profile
	for _, p := range profiles {
		if p.Name == decision.ProfileAny {
			anyP = p
		}
	}
	guessed := library.FileSourceGuessed("film", scene, path, qid)
	met := decision.CutoffMet(anyP, &decision.ExistingFile{QualityID: int(qid), SourceGuessed: guessed, Revision: quality.Revision{Version: 1}})
	if !guessed || met {
		t.Errorf("%s (recorded %s, scene name %q): source guessed %v, Any's Bluray-1080p cutoff met %v", filepath.Base(path), q.Name, scene, guessed, met)
	}
}

// A season of 720p files, S01E03's kept as it is (20 GiB, under "Size: over
// 10 GB" at -10000); a 1080p season pack is an upgrade over the others. The
// season's search still takes the pack for them, and its import leaves the
// kept file alone.
func TestASeasonPackUpgradesTheEpisodesAroundAKeptOne(t *testing.T) {
	t.Parallel()
	sd, hd := "Undertow.S01.720p.WEB-DL.DDP5.1.H.264-GRP", "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-NTb"
	files := func(name string, big int) []testfakes.TorrentFile {
		var out []testfakes.TorrentFile
		for n := 1; n <= 6; n++ {
			size := int64(1 << 30)
			if n == big {
				size = 20 << 30
			}
			out = append(out, testfakes.TorrentFile{Path: fmt.Sprintf(strings.Replace(name, "S01", "S01E%02d", 1)+".mkv", n), Size: size})
		}
		return out
	}
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: sd, Size: 25 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files(sd, 3)},
		{Title: hd, Size: 6 << 30, Age: 72 * time.Hour, Seeders: 50, TVDbID: 401001, Files: files(hd, 0)},
	})
	w.torznab.Hide(map[int]bool{1: true})
	tvMax(t, w, "WEBDL-720p", 0)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "firstSeason", "profileId": w.profiles["Any"], "search": true})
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
	sizeFormatScore(t, w.filmWorld, "Any", -10000)
	waitFor(t, "S01E03 flagged", 15*time.Second, func() bool {
		f, _ := w.episodes(t, id)["S01E03"]["file"].(map[string]any)
		return f != nil && f["fit"] != nil
	})
	e3 := w.episodes(t, id)["S01E03"]
	expect(t, w.c.do("POST", "/api/v1/fit/keep", map[string]any{"kind": "series", "id": int64(id), "episodeIds": []float64{e3["id"].(float64)}, "kept": true}, nil), http.StatusOK)
	w.torznab.Hide(map[int]bool{0: true})
	// The season's own search takes the pack for the others.
	var rs replaceSearch
	expect(t, w.c.do("GET", fmt.Sprintf("/api/v1/series/%s/releases?season=1", jsonNum(id)), nil, &rs), http.StatusOK)
	guid, idx := "", 0
	for _, d := range rs.Decisions {
		if d.Candidate.Title == hd {
			if len(d.Rejections) > 0 {
				t.Fatalf("the 1080p pack is refused around the kept S01E03: %+v", d.Rejections)
			}
			guid, idx = d.Candidate.GUID, d.Candidate.IndexerID
		}
	}
	if guid == "" {
		t.Fatalf("setup: the season's search doesn't list %s", hd)
	}
	expect(t, w.c.do("POST", fmt.Sprintf("/api/v1/series/%s/releases/grab", jsonNum(id)), map[string]any{"guid": guid, "indexerId": idx}, nil), http.StatusCreated)
	allSettled(t, w.filmWorld)
	eps := w.episodes(t, id)
	if f := eps["S01E03"]["file"].(map[string]any); f["size"].(float64) != 20<<30 {
		t.Fatalf("the kept S01E03 was replaced: now %v bytes (downloads: %s)", f["size"], downloadStates(t, w.filmWorld))
	}
	if f := eps["S01E01"]["file"].(map[string]any); f["quality"] != "WEBDL-1080p" {
		t.Fatalf("S01E01 wasn't upgraded by the 1080p pack: %v (downloads: %s)", f["quality"], downloadStates(t, w.filmWorld))
	}
}
