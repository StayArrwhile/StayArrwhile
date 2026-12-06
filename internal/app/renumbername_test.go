package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestRenumberedEpisodeFilesTakeTheirNewNames: TMDB splits Undertow's pilot
// in two, so every later episode moves up one with its file, but the files
// kept their names ("Undertow - S01E02.mkv" serving S01E03), and Plex and
// Jellyfin read the number from the name. With "Rename imported episodes"
// on, a refresh now renames each such file to match, with its subtitles,
// in an order that never lands one on another (E04's file moves on before
// E03's takes its old name), once the new numbering has held for half a
// day. With renaming off, before then, with the series busy, or with a new
// name taken by a file that isn't moving, the files keep their names until
// a later refresh can rename them; nothing is overwritten.
func TestRenumberedEpisodeFilesTakeTheirNewNames(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, nil)
	mediaSettings(t, w.filmWorld, map[string]any{"renameEpisodes": false,
		"seriesPattern": "{Series Title} ({Year})/Season {season:00}/{Series Title} - S{season:00}E{episode:00}"})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	sid := int64(sr["id"].(float64))
	db := w.h.app.DB.SQL
	season := filepath.Join(filepath.FromSlash(sr["path"].(string)), "Season 01")
	name := func(n int) string { return filepath.Join(season, "Undertow - S01E0"+string(rune('0'+n))+".mkv") }
	ids := map[int]int64{}
	for _, n := range []int{2, 3} {
		ids[n] = placeHeld(t, w.filmWorld, name(n), "episode file "+string(rune('0'+n)), "episode", sid,
			`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = ?`, sid, n)
	}
	// E02's file has a subtitle beside it, on record.
	srt := strings.TrimSuffix(name(2), ".mkv") + ".en.srt"
	if err := os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:02,000\nAhoy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO subtitle_files (media_file_id, lang, source, path, added_at, updated_at) VALUES (?, 'en', 'sidecar', ?, 1, 1)`,
		ids[2], filepath.ToSlash(srt)); err != nil {
		t.Fatal(err)
	}

	// TMDB splits the pilot in two, keeping each later episode's id.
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
	refresh := func() {
		t.Helper()
		w.clock.Advance(7 * time.Hour) // past the metadata cache
		if _, err := w.h.app.Series.Refresh(t.Context(), sid); err != nil {
			t.Fatal(err)
		}
	}
	there := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	marks := func() int {
		var n int
		_ = db.QueryRow(`SELECT count(*) FROM renumbered_files`).Scan(&n)
		return n
	}
	holds := func(n int) (int64, string) {
		var id int64
		var path string
		_ = db.QueryRow(`SELECT mf.id, mf.path FROM episodes e JOIN media_files mf ON mf.id = e.file_id
			WHERE e.series_id = ? AND e.season_number = 1 AND e.episode_number = ?`, sid, n).Scan(&id, &path)
		return id, path
	}
	kept := func(when string) {
		t.Helper()
		if !there(name(2)) || !there(name(3)) || marks() != 2 {
			t.Fatalf("%s: E02's and E03's old names there %v %v, %d marks; want both kept, marked", when, there(name(2)), there(name(3)), marks())
		}
	}

	// Renaming off: the episodes move with their files, which keep their names.
	refresh()
	if id, _ := holds(3); id != ids[2] {
		t.Fatalf("after the split S01E03 holds file %d, want %d", id, ids[2])
	}
	kept("renaming off")

	// On, but the new numbering hasn't held for half a day yet.
	mediaSettings(t, w.filmWorld, map[string]any{"renameEpisodes": true})
	refresh()
	kept("not held long enough")

	// It has, but an import has the series: left for the next refresh.
	unlock := w.h.app.Items.Lock("series", sid)
	refresh()
	unlock()
	kept("the series busy")

	// A stray file (on no record) has E04's new name: neither moves, since
	// E03's new name is E04's file until that has moved on.
	stray := name(4)
	if err := os.WriteFile(stray, []byte("not ours"), 0o644); err != nil {
		t.Fatal(err)
	}
	refresh()
	kept("a new name taken")
	if b, _ := os.ReadFile(stray); string(b) != "not ours" {
		t.Fatalf("the stray file was overwritten: %q", b)
	}

	// Gone: both take their new names, in order, the subtitle with E03's.
	if err := os.Remove(stray); err != nil {
		t.Fatal(err)
	}
	refresh()
	for n, want := range map[int]int{3: 2, 4: 3} {
		id, path := holds(n)
		if id != ids[want] || filepath.FromSlash(path) != name(n) {
			t.Errorf("S01E0%d holds file %d at %s, want file %d at %s", n, id, path, ids[want], name(n))
		}
		if b, err := os.ReadFile(name(n)); err != nil || string(b) != "episode file "+string(rune('0'+want)) {
			t.Errorf("%s holds %q (%v), want old E0%d's file", filepath.Base(name(n)), b, err, want)
		}
	}
	if there(name(2)) {
		t.Errorf("%s is still there", filepath.Base(name(2)))
	}
	newSrt := strings.TrimSuffix(name(3), ".mkv") + ".en.srt"
	var subPath string
	_ = db.QueryRow(`SELECT path FROM subtitle_files WHERE media_file_id = ?`, ids[2]).Scan(&subPath)
	if !there(newSrt) || there(srt) || filepath.FromSlash(subPath) != newSrt {
		t.Errorf("the subtitle: new name there %v, old there %v, on record as %s", there(newSrt), there(srt), subPath)
	}
	var renamed int
	_ = db.QueryRow(`SELECT count(*) FROM history WHERE series_id = ? AND event = 'renamed'`, sid).Scan(&renamed)
	if renamed != 2 || marks() != 0 {
		t.Errorf("%d renamed lines in History (want 2), %d marks left (want 0)", renamed, marks())
	}
}
