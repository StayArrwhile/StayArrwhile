package app_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// keepsItsNewFile checks each item (an episode or a track; its query gives a
// label, the file's path and its recorded size) holds a file of its own, on
// disk at the size the import recorded: not an old file, and not a path the
// recycle bin took.
func keepsItsNewFile(t *testing.T, w *filmWorld, what, query string, args []any) {
	t.Helper()
	rows, err := w.h.app.DB.SQL.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := map[string]string{}
	for rows.Next() {
		var label, path string
		var size int64
		if err := rows.Scan(&label, &path, &size); err != nil {
			t.Fatal(err)
		}
		if other, ok := seen[path]; ok {
			t.Errorf("%s %s and %s hold one file, %s", what, label, other, path)
		}
		seen[path] = label
		st, err := os.Stat(filepath.FromSlash(path))
		switch {
		case err != nil:
			t.Errorf("%s %s's file %s isn't there (%v): the import recycled it", what, label, filepath.Base(path), err)
		case st.Size() != size:
			t.Errorf("%s %s's file %s is %d bytes, want the new file's %d", what, label, filepath.Base(path), st.Size(), size)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) == 0 {
		t.Fatalf("no %s holds a file", what)
	}
}

// TestARenumberedSeasonPackKeepsEveryNewFile is item 182.2 (v0.4.4's
// release review, finding 2, on 150's neighbour 691a5dc): after TMDB
// renumbers a season, a pack's E03 lands on S01E03.mkv, E04's old file
// (a title-less pattern). nameTaken let it, the pack replaces E04 too, but
// the old file wasn't marked gone, so E04's step took S01E03.mkv as its
// old file, by then the new E03, and sent it to the bin with its
// subtitles: E03 pointed at nothing and was grabbed again. Class: every
// importer that replaces old files (episodes here, tracks below).
func TestARenumberedSeasonPackKeepsEveryNewFile(t *testing.T) {
	var files []testfakes.TorrentFile
	for ep := 1; ep <= 7; ep++ {
		files = append(files, testfakes.TorrentFile{Path: fmt.Sprintf("Undertow.S01E%02d.1080p.BluRay.x264-GRP.mkv", ep), Size: 2 << 20})
	}
	w := newSeriesWorld(t, []testfakes.Release{{Title: "Undertow.S01.1080p.BluRay.x264-GRP", Size: 12 << 30, Age: 200 * time.Hour, Seeders: 50,
		TVDbID: 401001, Files: files}})
	t.Parallel()
	mediaSettings(t, w.filmWorld, map[string]any{"seriesPattern": "{Series Title} ({Year})/Season {season:00}/{Series Title} - S{season:00}E{episode:00}"})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	sid := int64(sr["id"].(float64))
	season := filepath.Join(filepath.FromSlash(sr["path"].(string)), "Season 01")
	// The library held E02 and E03 at a lower quality, named by their numbers.
	for _, n := range []int{2, 3} {
		old := filepath.Join(season, fmt.Sprintf("Undertow - S01E%02d.mkv", n))
		placeHeld(t, w.filmWorld, old, fmt.Sprintf("old E%02d", n), "episode", sid,
			`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = ?`, sid, n)
		if _, err := w.h.app.DB.SQL.Exec(`UPDATE media_files SET quality_id = 4 WHERE path = ?`, filepath.ToSlash(old)); err != nil {
			t.Fatal(err)
		}
	}
	// TMDB splits the pilot in two: every later episode moves up one with its
	// file, so E03 now holds S01E02.mkv and E04 holds S01E03.mkv.
	eps := testfakes.Shows[0].Seasons[0].Episodes
	derived := func(n int) int { return 91001*10000 + 100 + n }
	split := []testfakes.Ep{
		{Number: 1, Title: "Slipway (Part One)", AirDate: eps[0].AirDate, Type: "standard", ID: derived(1)},
		{Number: 2, Title: "Slipway (Part Two)", AirDate: eps[0].AirDate, Type: "standard", ID: 919999002},
	}
	for _, e := range eps[1:] {
		e.ID = derived(e.Number)
		e.Number++
		split = append(split, e)
	}
	w.tmdb.SetSeason(91001, 1, split)
	w.clock.Advance(7 * time.Hour)
	if _, err := w.h.app.Series.Refresh(context.Background(), sid); err != nil {
		t.Fatal(err)
	}
	w.runJob(t, "missing_search") // the Bluray pack, for all seven
	waitFor(t, "the pack import", 30*time.Second, func() bool {
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM downloads WHERE status IN ('imported', 'blocked', 'failed')`).Scan(&n)
		return n > 0
	})
	keepsItsNewFile(t, w.filmWorld, "episode", `SELECT 'S01E' || printf('%02d', e.episode_number), mf.path, mf.size FROM episodes e
		JOIN media_files mf ON mf.id = e.file_id WHERE e.series_id = ? AND e.season_number = 1`, []any{sid})
	var held int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM episodes WHERE series_id = ? AND season_number = 1 AND file_id IS NOT NULL`, sid).Scan(&held)
	if held != len(split) {
		t.Errorf("%d of season 1's %d episodes hold a file after the pack", held, len(split))
	}
}
