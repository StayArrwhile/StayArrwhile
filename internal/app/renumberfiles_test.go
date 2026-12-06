package app_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// noTemporaryNames fails when a loop's temporary name is left in Season 01.
func (r *renumberWorld) noTemporaryNames(t *testing.T) {
	t.Helper()
	entries, _ := os.ReadDir(r.season)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "stayarr-renumbering-") {
			t.Errorf("%s is left in the season folder", e.Name())
		}
	}
}

// subtitleOnRecord is the path on record for file id's subtitle.
func (r *renumberWorld) subtitleOnRecord(id int64) string {
	var p string
	_ = r.w.h.app.DB.SQL.QueryRow(`SELECT path FROM subtitle_files WHERE media_file_id = ?`, id).Scan(&p)
	return filepath.FromSlash(p)
}

// TestSwappedEpisodesSwapNames: TMDB swaps two episodes (it corrects an
// airing order). Each file's new name is the other's old one, a loop, which
// was left alone without a word: the records followed, the names never
// did, and the marks stayed for good. One file now steps aside under a
// temporary name, with its subtitle; every step still refuses a taken name.
func TestSwappedEpisodesSwapNames(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 2, 3)
	r.subtitle(t, 2, "subtitle of file 2")
	r.subtitle(t, 3, "subtitle of file 3")
	r.refresh(t, reordered(map[int]int{2: 3, 3: 2}))
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	r.wantNamed(t, 3, 2)
	r.wantNamed(t, 2, 3)
	for n, was := range map[int]int{3: 2, 2: 3} {
		if got, want := contents(r.srt(n)), fmt.Sprintf("subtitle of file %d", was); got != want {
			t.Errorf("%s holds %q, want %q", filepath.Base(r.srt(n)), got, want)
		}
		if got := r.subtitleOnRecord(r.ids[was]); got != r.srt(n) {
			t.Errorf("file %d's subtitle is on record at %s, want %s", r.ids[was], got, r.srt(n))
		}
	}
	r.noTemporaryNames(t)
	if m, l := r.marks(t), r.renamedLines(t); m != 0 || l != 2 {
		t.Errorf("%d marks left (want 0), %d renamed lines in History (want 2)", m, l)
	}
}

// TestAnEpisodeMovedEarlierRenamesTheLoop: E05 becomes E02 and E02..E04
// move up one. Every reorder inside a season is a loop of names.
func TestAnEpisodeMovedEarlierRenamesTheLoop(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 2, 3, 4, 5)
	r.refresh(t, reordered(map[int]int{5: 2, 2: 3, 3: 4, 4: 5}))
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	r.wantNamed(t, 2, 5)
	r.wantNamed(t, 3, 2)
	r.wantNamed(t, 4, 3)
	r.wantNamed(t, 5, 4)
	r.noTemporaryNames(t)
}

// TestALoopThatCantFinishPutsTheFileBack: on a swap, the second file can't
// take its new name (the share refuses, once): the first, which stepped
// aside, goes back to its own name, and both wait, marked, for the next
// try, which renames them. When even the way back is refused, the first
// waits under the temporary name, on record there, and the next refresh
// finishes the loop.
func TestALoopThatCantFinishPutsTheFileBack(t *testing.T) {
	t.Parallel()
	for _, refusals := range []int32{1, 2} {
		t.Run(fmt.Sprintf("refused %d times", refusals), func(t *testing.T) {
			t.Parallel()
			var left atomic.Int32
			left.Store(refusals)
			refuse := func(o *app.Options) {
				o.Rename = func(from, to string) error {
					if filepath.Base(to) == "Undertow - S01E02.mkv" && left.Add(-1) >= 0 {
						return errors.New("the share said no")
					}
					return fsx.RenameNoReplace(from, to)
				}
			}
			r := newRenumberWorldWith(t, true, refuse, 2, 3)
			r.refresh(t, reordered(map[int]int{2: 3, 3: 2}))
			r.settle(t)
			if refusals == 1 {
				for _, n := range []int{2, 3} {
					if id, path := r.holds(5 - n); id != r.ids[n] || filepath.FromSlash(path) != r.name(n) || contents(r.name(n)) != fmt.Sprintf("episode file %d", n) {
						t.Errorf("file %d is on record at %s, holding %q at its old name: want it back there", r.ids[n], filepath.Base(path), contents(r.name(n)))
					}
				}
				r.noTemporaryNames(t)
			} else {
				var path string
				_ = r.w.h.app.DB.SQL.QueryRow(`SELECT path FROM media_files WHERE id = ?`, r.ids[2]).Scan(&path)
				if !strings.HasPrefix(filepath.Base(path), "stayarr-renumbering-") || contents(filepath.FromSlash(path)) != "episode file 2" {
					t.Errorf("file %d is on record at %s, holding %q: want it waiting under its temporary name", r.ids[2], path, contents(filepath.FromSlash(path)))
				}
			}
			if m := r.marks(t); m != 2 {
				t.Errorf("%d marks, want both kept", m)
			}
			if c := r.renumberCheck(t); c == nil || !strings.Contains(c.Detail, "the share said no") {
				t.Errorf("the System screen says %+v, want why", c)
			}
			r.refresh(t, nil)
			if t.Failed() {
				r.dump(t)
			}
			r.wantNamed(t, 3, 2)
			r.wantNamed(t, 2, 3)
			r.noTemporaryNames(t)
			if c := r.renumberCheck(t); c != nil {
				t.Errorf("the System screen still says %q", c.Detail)
			}
		})
	}
}

// TestASidecarThatCantFollowKeepsItsVideoWhereItIs: a subtitle left from
// an earlier E04 file (no video beside it) has the name old E03's subtitle
// needs. That subtitle used to stay behind, and old E02's video then took
// its name: old E03's subtitle sat beside, and named after, another
// episode's video, and nothing tried again. Now a file takes a name only
// when nothing is named after it there, and all of a file moves or none of
// it: neither file moves, the System screen says what's in the way, and
// once it's gone both are renamed with their subtitles.
func TestASidecarThatCantFollowKeepsItsVideoWhereItIs(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 2, 3)
	r.subtitle(t, 2, "subtitle of file 2")
	r.subtitle(t, 3, "subtitle of file 3")
	if err := os.WriteFile(r.srt(4), []byte("stray"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.refresh(t, splitPilot())
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	for _, n := range []int{2, 3} {
		if got, want := contents(r.name(n)), fmt.Sprintf("episode file %d", n); got != want {
			t.Errorf("%s holds %q, want %q (kept)", filepath.Base(r.name(n)), got, want)
		}
		if got, want := contents(r.srt(n)), fmt.Sprintf("subtitle of file %d", n); got != want {
			t.Errorf("beside %s sits %s holding %q, want its own %q", filepath.Base(r.name(n)), filepath.Base(r.srt(n)), got, want)
		}
	}
	if contents(r.srt(4)) != "stray" {
		t.Errorf("the stray subtitle was changed")
	}
	if m := r.marks(t); m != 2 {
		t.Errorf("%d marks, want both kept", m)
	}
	c := r.renumberCheck(t)
	if c == nil || !strings.Contains(c.Detail, "Undertow - S01E04.en.srt is already there, named after its new name. Move or delete it, then refresh the series") {
		t.Fatalf("the System screen says %+v, want what's in the way and what to do", c)
	}

	if err := os.Remove(r.srt(4)); err != nil {
		t.Fatal(err)
	}
	r.refresh(t, nil)
	r.wantNamed(t, 3, 2)
	r.wantNamed(t, 4, 3)
	for n, was := range map[int]int{3: 2, 4: 3} {
		if got, want := contents(r.srt(n)), fmt.Sprintf("subtitle of file %d", was); got != want {
			t.Errorf("%s holds %q, want %q", filepath.Base(r.srt(n)), got, want)
		}
		if got := r.subtitleOnRecord(r.ids[was]); got != r.srt(n) {
			t.Errorf("file %d's subtitle is on record at %s, want %s", r.ids[was], got, r.srt(n))
		}
	}
	if c := r.renumberCheck(t); c != nil {
		t.Errorf("the System screen still says %q", c.Detail)
	}
}

// TestAStopBetweenRenameAndRecordIsFinished: the file is renamed, then its
// record changed. A stop between the two (a kill, a power cut) left the
// file under its new name and the record on the old one; every refresh
// then said the file wasn't there, and the disk scan dropped the record:
// History said "missing from disk" and the episode was wanted again while
// its file sat in the folder. The next refresh now adopts it there, and a
// disk scan before it leaves a rename that was under way alone.
func TestAStopBetweenRenameAndRecordIsFinished(t *testing.T) {
	t.Parallel()
	for _, recorded := range []bool{false, true} {
		t.Run(fmt.Sprintf("under way on record=%v", recorded), func(t *testing.T) {
			t.Parallel()
			r := newRenumberWorld(t, false, 2, 3) // off: the refresh only marks
			r.subtitle(t, 3, "subtitle of file 3")
			r.refresh(t, splitPilot())
			if r.marks(t) != 2 {
				t.Fatalf("%d marks, want 2", r.marks(t))
			}
			// The first step with renaming on (E04's file moves on before
			// E03's takes its old name), and then the process stops.
			if recorded {
				if _, err := r.w.h.app.DB.SQL.Exec(`UPDATE renumbered_files SET renaming_to = ? WHERE media_file_id = ?`,
					filepath.ToSlash(r.name(4)), r.ids[3]); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Rename(r.name(3), r.name(4)); err != nil {
				t.Fatal(err)
			}
			if recorded {
				r.w.runJob(t, "disk_scan")
				if id, _ := r.holds(4); id != r.ids[3] {
					t.Fatalf("the disk scan dropped S01E04's file (it holds %d): a rename was under way", id)
				}
			}
			mediaSettings(t, r.w.filmWorld, map[string]any{"renameEpisodes": true})
			r.refresh(t, nil)
			if id, path := r.holds(4); id != r.ids[3] || filepath.FromSlash(path) != r.name(4) {
				t.Errorf("S01E04 is on record as file %d at %s; its file is at %s", id, filepath.Base(path), filepath.Base(r.name(4)))
			}
			if got := contents(r.srt(4)); got != "subtitle of file 3" {
				t.Errorf("%s holds %q, want old E03's subtitle, which followed", filepath.Base(r.srt(4)), got)
			}
			if got := r.subtitleOnRecord(r.ids[3]); got != r.srt(4) {
				t.Errorf("old E03's subtitle is on record at %s, want %s", got, r.srt(4))
			}
			r.settle(t)
			r.w.runJob(t, "disk_scan")
			if t.Failed() {
				r.dump(t)
			}
			r.wantNamed(t, 3, 2)
			r.wantNamed(t, 4, 3)
			if n := r.count(t, `SELECT count(*) FROM history WHERE series_id = ? AND event = 'deleted'`, r.sid); n != 0 {
				t.Errorf("%d 'deleted' lines in History, want none", n)
			}
		})
	}
}

// TestARecordFailurePutsTheFileBack: when the new name can't be recorded,
// the file and its subtitle go back to their old names and keep their
// marks, and the file before it in line waits.
func TestARecordFailurePutsTheFileBack(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 2, 3)
	r.subtitle(t, 3, "subtitle of file 3")
	if _, err := r.w.h.app.DB.SQL.Exec(fmt.Sprintf(`CREATE TRIGGER no_new_path BEFORE UPDATE OF path ON media_files WHEN NEW.id = %d
		BEGIN SELECT RAISE(ABORT, 'the record cannot be changed'); END`, r.ids[3])); err != nil {
		t.Fatal(err)
	}
	r.refresh(t, splitPilot())
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	for _, n := range []int{2, 3} {
		if got, want := contents(r.name(n)), fmt.Sprintf("episode file %d", n); got != want {
			t.Errorf("%s holds %q, want %q (put back)", filepath.Base(r.name(n)), got, want)
		}
	}
	if got := contents(r.srt(3)); got != "subtitle of file 3" {
		t.Errorf("%s holds %q, want it put back", filepath.Base(r.srt(3)), got)
	}
	if got := r.subtitleOnRecord(r.ids[3]); got != r.srt(3) {
		t.Errorf("the subtitle is on record at %s, want %s", got, r.srt(3))
	}
	if r.marks(t) != 2 || r.count(t, `SELECT count(*) FROM renumbered_files WHERE renaming_to != ''`) != 0 {
		t.Errorf("%d marks (want 2 kept), none still renaming", r.marks(t))
	}
}

// TestATwoEpisodeFileFollowsASplitAndItsReturn: one file for E02 and E03
// takes "S01E03-E04" after the split, and its name back when TMDB takes the
// split back.
func TestATwoEpisodeFileFollowsASplitAndItsReturn(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 4)
	db := r.w.h.app.DB.SQL
	multi := filepath.Join(r.season, "Undertow - S01E02-E03.mkv")
	mid := placeHeld(t, r.w.filmWorld, multi, "episodes 2 and 3", "episode", r.sid,
		`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number IN (2, 3)`, r.sid)
	at := func() string {
		var p string
		_ = db.QueryRow(`SELECT path FROM media_files WHERE id = ?`, mid).Scan(&p)
		return filepath.FromSlash(p)
	}
	r.refresh(t, splitPilot())
	r.settle(t)
	r.wantNamed(t, 5, 4)
	if want := filepath.Join(r.season, "Undertow - S01E03-E04.mkv"); contents(want) != "episodes 2 and 3" || at() != want {
		t.Errorf("the two-episode file: %s holds %q, on record at %s", filepath.Base(want), contents(want), at())
	}
	r.refresh(t, reordered(nil))
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	r.wantNamed(t, 4, 4)
	if contents(multi) != "episodes 2 and 3" || at() != multi {
		t.Errorf("the two-episode file after TMDB took the split back: %s holds %q, on record at %s", filepath.Base(multi), contents(multi), at())
	}
	if m := r.marks(t); m != 0 {
		t.Errorf("%d marks left, want 0", m)
	}
}

// TestAFileMovedToAnotherSeasonTakesEverythingNamedAfterIt: TMDB moves
// season 1's last episode to the end of season 2. Its file goes to the
// Season 02 folder (made with the folder permissions set), with its
// subtitle and its "-thumb.jpg" artwork, which used to be left behind; the
// media servers are asked to rescan both folders.
func TestAFileMovedToAnotherSeasonTakesEverythingNamedAfterIt(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 6)
	mediaSettings(t, r.w.filmWorld, map[string]any{"setPermissions": true, "folderMode": "770", "fileMode": "660"})
	if err := os.WriteFile(r.srt(6), []byte("subtitle of file 6"), 0o644); err != nil {
		t.Fatal(err)
	}
	thumb := strings.TrimSuffix(r.name(6), ".mkv") + "-thumb.jpg"
	if err := os.WriteFile(thumb, []byte("thumb of file 6"), 0o644); err != nil {
		t.Fatal(err)
	}
	s2 := append([]testfakes.Ep(nil), testfakes.Shows[0].Seasons[1].Episodes...)
	moved := testfakes.Shows[0].Seasons[0].Episodes[5]
	moved.ID, moved.Number = tmdbEpisodeID(6), 9
	r.w.tmdb.SetSeason(91001, 2, append(s2, moved))
	r.refresh(t, reordered(nil)[:5])
	renamed := r.w.h.app.Bus.Subscribe(16, func(e events.Event) bool { return e.Type == importer.EventRenamed })
	defer renamed.Close()
	r.settle(t)
	s2dir := filepath.Join(r.root, "Season 02")
	want := filepath.Join(s2dir, "Undertow - S02E09")
	var path string
	_ = r.w.h.app.DB.SQL.QueryRow(`SELECT path FROM media_files WHERE id = ?`, r.ids[6]).Scan(&path)
	if contents(want+".mkv") != "episode file 6" || filepath.FromSlash(path) != want+".mkv" {
		t.Errorf("the moved episode's file: %s holds %q, on record at %s", want+".mkv", contents(want+".mkv"), path)
	}
	if contents(want+".en.srt") != "subtitle of file 6" || contents(want+"-thumb.jpg") != "thumb of file 6" {
		t.Errorf("its subtitle (%q) and artwork (%q) didn't follow", contents(want+".en.srt"), contents(want+"-thumb.jpg"))
	}
	if left, _ := os.ReadDir(r.season); len(left) != 0 {
		t.Errorf("%d files left in Season 01, want none", len(left))
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(s2dir); err != nil || st.Mode().Perm() != 0o770 {
			t.Errorf("Season 02 was made %v (%v), want the folder mode set, 770", st.Mode().Perm(), err)
		}
	}
	select {
	case e := <-renamed.C:
		paths, _ := e.Data.(map[string]any)["paths"].([]string)
		if !slices.Contains(paths, filepath.ToSlash(r.name(6))) || !slices.Contains(paths, filepath.ToSlash(want+".mkv")) {
			t.Errorf("the media servers are asked to rescan %v, want both folders", paths)
		}
	default:
		t.Errorf("no %s event", importer.EventRenamed)
	}
}

// TestAnimeAbsoluteNamesFollowASplitInAnEarlierSeason: named by absolute
// number, a later season's files go stale after a split in an earlier one:
// their episodes don't move, but every absolute number after the split
// goes up one ("Season 02/… - 007.mkv" was absolute 008).
func TestAnimeAbsoluteNamesFollowASplitInAnEarlierSeason(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, nil)
	mediaSettings(t, w.filmWorld, map[string]any{"renameEpisodes": true,
		"animePattern": "{Series Title} ({Year})/Season {season:00}/{Series Title} - {absolute:000}"})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "seriesType": "anime"})
	r := &renumberWorld{w: w, sid: int64(sr["id"].(float64)), root: filepath.FromSlash(sr["path"].(string))}
	placeHeld(t, w.filmWorld, filepath.Join(r.root, "Season 01", "Undertow - 006.mkv"), "S01E06, absolute 6", "episode", r.sid,
		`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = 6`, r.sid)
	placeHeld(t, w.filmWorld, filepath.Join(r.root, "Season 02", "Undertow - 007.mkv"), "S02E01, absolute 7", "episode", r.sid,
		`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 2 AND episode_number = 1`, r.sid)
	r.refresh(t, splitPilot())
	r.settle(t)
	rows, err := w.h.app.DB.SQL.Query(`SELECT e.season_number, e.episode_number, e.absolute_number, mf.path FROM episodes e
		JOIN media_files mf ON mf.id = e.file_id WHERE e.series_id = ? ORDER BY 1, 2`, r.sid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s, n, abs int64
		var path string
		if err := rows.Scan(&s, &n, &abs, &path); err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(r.root, fmt.Sprintf("Season %02d", s), fmt.Sprintf("Undertow - %03d.mkv", abs))
		if filepath.FromSlash(path) != want || !strings.HasPrefix(contents(want), fmt.Sprintf("S%02dE", s)) {
			t.Errorf("S%02dE%02d is absolute %03d now, but its file is on record at %s (and %s holds %q)", s, n, abs, filepath.Base(path),
				filepath.Base(want), contents(want))
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

// TestARenumberedFileKeepsItsQualityInTheDefaultName: with the default
// pattern, the new name is the one an import would give the file now,
// from its record: its title, quality and release group.
func TestARenumberedFileKeepsItsQualityInTheDefaultName(t *testing.T) {
	t.Parallel()
	w := newSeriesWorld(t, nil)
	mediaSettings(t, w.filmWorld, map[string]any{"renameEpisodes": true})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	r := &renumberWorld{w: w, sid: int64(sr["id"].(float64)), root: filepath.FromSlash(sr["path"].(string))}
	r.season = filepath.Join(r.root, "Season 01")
	old := filepath.Join(r.season, "Undertow - S01E02 - The Lamp Room [WEBDL-1080p].mkv")
	id := placeHeld(t, w.filmWorld, old, "episode file 2", "episode", r.sid,
		`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = 2`, r.sid)
	if _, err := w.h.app.DB.SQL.Exec(`UPDATE media_files SET quality_id = 3, scene_name = 'Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP', release_group = 'GRP'
		WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	r.refresh(t, splitPilot())
	r.settle(t)
	var path string
	_ = w.h.app.DB.SQL.QueryRow(`SELECT path FROM media_files WHERE id = ?`, id).Scan(&path)
	entries, _ := os.ReadDir(r.season)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if !strings.Contains(filepath.Base(path), "S01E03") || !strings.Contains(filepath.Base(path), "The Lamp Room") ||
		contents(filepath.FromSlash(path)) != "episode file 2" || len(names) != 1 {
		t.Errorf("the file is on record at %s, and Season 01 holds %v", filepath.Base(path), names)
	}
	t.Logf("renamed to %s", filepath.Base(path))
}
