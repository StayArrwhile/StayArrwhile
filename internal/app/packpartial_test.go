package app_test

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestInterruptedPackImportRecordsWhatItPlaced is audit R3-3 (field notes
// item 127): a season pack is imported episode by episode, and recorded
// only after the last. When the share dropped part-way, the episodes
// already placed were in the library (a usenet pack's gone from the
// download folder) with no record, still linked to old files that were
// recycled. Those placed are now recorded when an import stops.
func TestInterruptedPackImportRecordsWhatItPlaced(t *testing.T) {
	t.Parallel()
	var moved atomic.Int32
	w := newSeriesWorldWith(t, nil, func(o *app.Options) {
		o.Rename = func(from, to string) error {
			// The share drops as the 3rd episode moves into place.
			if strings.HasSuffix(filepath.Base(from), ".partial") && strings.Contains(filepath.ToSlash(to), "/tv/") {
				if moved.Add(1) == 3 {
					return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EIO}
				}
			}
			return os.Rename(from, to)
		}
	})
	title := "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-NTb"
	nzb := testfakes.NewIndexer(false, "ixkey-newznab", []testfakes.Release{{Title: title, Size: 12 << 30, Age: 200 * time.Hour, Grabs: 30, TVDbID: 401001}})
	t.Cleanup(nzb.Close)
	sab := testfakes.NewSAB("sab-api-key-1234", filepath.Join(w.downloads, "complete"))
	t.Cleanup(sab.Close)
	var files []testfakes.TorrentFile
	for ep := 1; ep <= 6; ep++ {
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.WEB-DL.DDP5.1.H.264-NTb.mkv", ep), Size: 2 << 20})
	}
	sab.Files[title] = files
	expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": "Harbour", "kind": "newznab", "url": nzb.URL, "apiKey": "ixkey-newznab",
		"priority": 10, "enabled": true, "enableRss": false, "enableSearch": true}, nil), http.StatusCreated)
	u, _ := url.Parse(sab.URL)
	port, _ := strconv.Atoi(u.Port())
	expect(t, w.c.do("POST", "/api/v1/clients", map[string]any{"kind": "sabnzbd", "name": "SABnzbd", "host": u.Hostname(), "port": port,
		"secret": "sab-api-key-1234", "category": "stayarr-films", "tvCategory": "stayarr-tv", "enabled": true, "removeCompleted": false}, nil), http.StatusCreated)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "search": true})
	var status string
	waitFor(t, "the pack import to stop at the 3rd episode", 30*time.Second, func() bool {
		_ = w.h.app.DB.SQL.QueryRow(`SELECT status FROM downloads WHERE item_kind = 'series'`).Scan(&status)
		return status == "blocked"
	})
	var rows, linked int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM media_files WHERE kind = 'episode' AND item_id = ?`, int64(sr["id"].(float64))).Scan(&rows)
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM episodes WHERE series_id = ? AND file_id IS NOT NULL`, int64(sr["id"].(float64))).Scan(&linked)
	if rows != 2 || linked != 2 {
		t.Fatalf("2 episodes were placed before the share dropped: %d file records, %d episodes linked (want 2 and 2)", rows, linked)
	}
}

// TestDoubleEpisodeFileIsReplaced is audit R3-4 (field notes item 127):
// the library held "S01E01-E02" as one file, and a season pack with
// separate E01 and E02 files replaced it. Each new file found the old one
// still holding the other episode, so neither recycled it: it stayed on
// disk and in the library, holding nothing. It now goes with the import.
func TestDoubleEpisodeFileIsReplaced(t *testing.T) {
	t.Parallel()
	var files []testfakes.TorrentFile
	for ep := 1; ep <= 6; ep++ {
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.BluRay.x264-GRP.mkv", ep), Size: 2 << 20})
	}
	w := newSeriesWorld(t, []testfakes.Release{{Title: "Undertow.S01.1080p.BluRay.x264-GRP", Size: 12 << 30, Age: 200 * time.Hour, Seeders: 50,
		TVDbID: 401001, Files: files}})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "profileId": w.profiles["Any"]})
	sid := int64(sr["id"].(float64))
	old := filepath.Join(filepath.FromSlash(sr["path"].(string)), "Season 01", "Undertow - S01E01-E02 [HDTV-720p].mkv")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("old double episode"), 0o644); err != nil {
		t.Fatal(err)
	}
	db := w.h.app.DB.SQL
	var oldID int64
	if err := db.QueryRow(`INSERT INTO media_files (kind, item_id, path, size, quality_id, languages_json, mediainfo_json, date_added)
		VALUES ('episode', ?, ?, 18, 4, '[]', '{}', 1) RETURNING id`, sid, filepath.ToSlash(old)).Scan(&oldID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number IN (1, 2)`, oldID, sid); err != nil {
		t.Fatal(err)
	}
	w.runJob(t, "missing_search")
	waitFor(t, "the pack import", 30*time.Second, func() bool {
		var n int
		_ = db.QueryRow(`SELECT count(*) FROM episodes e JOIN media_files mf ON mf.id = e.file_id
			WHERE e.series_id = ? AND e.season_number = 1 AND mf.path LIKE '%Bluray-1080p%'`, sid).Scan(&n)
		return n == 6
	})
	var rows int
	_ = db.QueryRow(`SELECT count(*) FROM media_files WHERE path = ?`, filepath.ToSlash(old)).Scan(&rows)
	if _, err := os.Stat(old); rows != 0 || err == nil {
		t.Fatalf("the replaced double-episode file is still there: record %d, on disk %v", rows, err == nil)
	}
}

// TestRenumberedEpisodesKeepFilesOnTheirNumbers is audit R3-7 (field notes
// item 127): when a season's episodes change and each number keeps its
// TMDB id (the fake derives ids from numbers here), a refresh keeps each
// file on its number and takes the new title for it. When TMDB keeps an
// episode's id and moves it to another number, the file follows the
// episode instead (item 150, TestARenumberedEpisodeKeepsItsFile).
func TestRenumberedEpisodesKeepFilesOnTheirNumbers(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, nil)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	sid := int64(sr["id"].(float64))
	db := w.h.app.DB.SQL
	var fileID int64
	if err := db.QueryRow(`INSERT INTO media_files (kind, item_id, path, size, quality_id, languages_json, mediainfo_json, date_added)
		VALUES ('episode', ?, '/tv/Undertow/Season 01/Undertow - S01E02.mkv', 1, 3, '[]', '{}', 1) RETURNING id`, sid).Scan(&fileID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = 2`, fileID, sid); err != nil {
		t.Fatal(err)
	}
	// TMDB splits the pilot in two; the rest of season 1 moves up one.
	eps := testfakes.Shows[0].Seasons[0].Episodes // Undertow's season 1
	split := []testfakes.Ep{{Number: 1, Title: "Slipway (Part One)", AirDate: eps[0].AirDate, Type: "standard"},
		{Number: 2, Title: "Slipway (Part Two)", AirDate: eps[0].AirDate, Type: "standard"}}
	for _, e := range eps[1:] {
		e.Number++
		split = append(split, e)
	}
	w.tmdb.SetSeason(91001, 1, split)
	w.clock.Advance(7 * time.Hour) // past the metadata cache
	if _, err := w.h.app.Series.Refresh(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	var title string
	var onE2 int64
	if err := db.QueryRow(`SELECT title, coalesce(file_id, 0) FROM episodes WHERE series_id = ? AND season_number = 1 AND episode_number = 2`, sid).Scan(&title, &onE2); err != nil {
		t.Fatal(err)
	}
	if onE2 != fileID || title != "Slipway (Part Two)" {
		t.Errorf("S01E02 after the renumbering: %q holding file %d, want TMDB's new title holding the file %d", title, onE2, fileID)
	}
	var n int
	_ = db.QueryRow(`SELECT count(*) FROM episodes WHERE series_id = ? AND season_number = 1`, sid).Scan(&n)
	if n != 7 {
		t.Errorf("season 1 has %d episodes after the split, want 7", n)
	}
}

// TestARenumberedEpisodeKeepsItsFile is item 150 (audit R3-7, proved with
// stage 2's strict fake): TMDB keeps an episode's id when it renumbers a
// season. It splits Undertow's pilot in two, so every later episode moves up
// one with its id, and the new second part is a new id. Upserted by number,
// S01E02's file stayed on number 2, now the pilot's second part, and number
// 7, the old E6 the library holds, arrived wanted and would have been
// downloaded again. Class: every episode a refresh finds under a new number
// by its TMDB id. It keeps its row, its file and its monitoring, and only
// the episode that is really new is wanted. The files keep their old names
// on disk, so what reads the library afterwards (a disk scan, with Found on
// disk, and a search for what's missing) must not undo it by the name.
func TestARenumberedEpisodeKeepsItsFile(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, nil)
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	sid := int64(sr["id"].(float64))
	db := w.h.app.DB.SQL
	season := filepath.Join(filepath.FromSlash(sr["path"].(string)), "Season 01")
	file := func(name string, number int) int64 {
		t.Helper()
		p := filepath.Join(season, name)
		if err := os.MkdirAll(season, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		var id int64
		if err := db.QueryRow(`INSERT INTO media_files (kind, item_id, path, size, quality_id, languages_json, mediainfo_json, date_added)
			VALUES ('episode', ?, ?, ?, 3, '[]', '{}', 1) RETURNING id`, sid, filepath.ToSlash(p), len(name)).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = ?`, id, sid, number); err != nil {
			t.Fatal(err)
		}
		return id
	}
	e2 := file("Undertow - S01E02.mkv", 2)
	eps := testfakes.Shows[0].Seasons[0].Episodes // Undertow's season 1
	last := len(eps)
	e6 := file(fmt.Sprintf("Undertow - S01E%02d.mkv", last), last)
	derived := func(n int) int { return 91001*10000 + 100 + n } // the fake's id for S01En
	split := []testfakes.Ep{
		{Number: 1, Title: "Slipway (Part One)", AirDate: eps[0].AirDate, Type: "standard", ID: derived(1)},
		{Number: 2, Title: "Slipway (Part Two)", AirDate: eps[0].AirDate, Type: "standard", ID: 919999002}, // new
	}
	for _, e := range eps[1:] {
		e.ID = derived(e.Number)
		e.Number++
		split = append(split, e)
	}
	w.tmdb.SetSeason(91001, 1, split)
	w.clock.Advance(7 * time.Hour) // past the metadata cache
	if _, err := w.h.app.Series.Refresh(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	type ep struct {
		title string
		tmdb  int64
		file  int64
	}
	check := func(after string) {
		t.Helper()
		got := map[int]ep{}
		rows, err := db.Query(`SELECT episode_number, title, tmdb_id, coalesce(file_id, 0) FROM episodes WHERE series_id = ? AND season_number = 1`, sid)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var n int
			var e ep
			if err := rows.Scan(&n, &e.title, &e.tmdb, &e.file); err != nil {
				t.Fatal(err)
			}
			got[n] = e
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err) // item 175: a read that stops early is said
		}
		if len(got) != last+1 {
			t.Fatalf("after %s, season 1 has %d episodes, want %d: %+v", after, len(got), last+1, got)
		}
		if e := got[3]; e.file != e2 || e.tmdb != int64(derived(2)) || e.title != eps[1].Title {
			t.Errorf("after %s, S01E02, now number 3: %+v; want %q holding its file %d", after, e, eps[1].Title, e2)
		}
		if e := got[last+1]; e.file != e6 || e.tmdb != int64(derived(last)) {
			t.Errorf("after %s, the old last episode, now number %d: %+v; want its file %d, so it isn't wanted again", after, last+1, e, e6)
		}
		if e := got[2]; e.file != 0 || e.title != "Slipway (Part Two)" {
			t.Errorf("after %s, number 2, the pilot's new second part: %+v; want it new, with no file", after, e)
		}
		var links int
		_ = db.QueryRow(`SELECT count(*) FROM episodes WHERE series_id = ? AND file_id IS NOT NULL`, sid).Scan(&links)
		if links != 2 {
			t.Errorf("after %s, %d episodes hold a file; want 2, one each", after, links)
		}
	}
	check("the refresh")
	w.runJob(t, "disk_scan") // the disk scan, and Found on disk with it
	check("a disk scan")
	w.runJob(t, "missing_search")
	check("a search for what's missing")
}

// TestARenumberingThatCantMoveStillRefreshes is item 150's guard: a move
// whose new place stays held must stay too, and so must a move onto the
// place of one that stays, or two moves onto one place. Taken in turn,
// those put two rows on one number, the refresh failed on the season's
// unique number, and it failed the same way every time after.
func TestARenumberingThatCantMoveStillRefreshes(t *testing.T) {
	t.Parallel()
	derived := func(n int) int { return 91001*10000 + 100 + n } // the fake's id for S01En
	for _, c := range []struct {
		name string
		at   map[int]int // TMDB id → its new number
	}{
		// E6 is gone from TMDB, so E5 can't move to 6, and E4 can't move
		// onto E5's place, held because E5 stays.
		{"a chain held by an episode TMDB dropped", map[int]int{derived(1): 1, derived(2): 2, derived(3): 3, 919999004: 4, derived(4): 5, derived(5): 6}},
		// TMDB lists E2 and E3 both as number 7.
		{"two moves onto one place", map[int]int{derived(1): 1, derived(4): 4, derived(5): 5, derived(6): 6, derived(2): 7, derived(3): 7}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w := newSeriesWorld(t, nil)
			sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
			sid := int64(sr["id"].(float64))
			eps := testfakes.Shows[0].Seasons[0].Episodes // Undertow's season 1
			var list []testfakes.Ep
			for id, n := range c.at {
				e := testfakes.Ep{Number: n, Title: fmt.Sprintf("Listed %d", id), AirDate: eps[0].AirDate, Type: "standard", ID: id}
				list = append(list, e)
			}
			slices.SortFunc(list, func(a, b testfakes.Ep) int { return cmp.Or(a.Number-b.Number, a.ID-b.ID) })
			w.tmdb.SetSeason(91001, 1, list)
			w.clock.Advance(7 * time.Hour) // past the metadata cache
			if _, err := w.h.app.Series.Refresh(context.Background(), sid); err != nil {
				t.Fatalf("the refresh failed: %v", err)
			}
		})
	}
}
