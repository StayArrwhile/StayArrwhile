package app_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestARenumberingTMDBTakesBackIsFollowed: TMDB splits the pilot (the
// files follow, and with renaming on take their new names), then takes the
// split back (a contributor's edit undone). The split's "Part Two" row,
// which TMDB no longer lists and which holds nothing, used to hold the
// place the others had to move back to: the moves stayed, and the rows
// were then saved over by number, so every file served the episode after
// its own, renamed one number off for good, and E02 was wanted again. Now
// the empty row gives way: each file is back on its own episode, under its
// own name, and nothing is left marked.
func TestARenumberingTMDBTakesBackIsFollowed(t *testing.T) {
	t.Parallel()
	for _, rename := range []bool{true, false} {
		t.Run(fmt.Sprintf("rename=%v", rename), func(t *testing.T) {
			t.Parallel()
			r := newRenumberWorld(t, rename, 2, 3, 4)
			r.refresh(t, splitPilot())
			r.settle(t)
			if rename {
				r.wantNamed(t, 3, 2)
				r.wantNamed(t, 5, 4)
			}
			r.refresh(t, reordered(nil)) // TMDB as it was
			r.settle(t)
			if t.Failed() {
				r.dump(t)
			}
			for _, n := range []int{2, 3, 4} {
				r.wantNamed(t, n, n)
			}
			if n := r.count(t, `SELECT count(*) FROM episodes WHERE series_id = ? AND season_number = 1`, r.sid); n != 6 {
				t.Errorf("season 1 has %d episodes on record, want TMDB's 6 (Part Two's row, holding nothing, goes)", n)
			}
			if m := r.marks(t); m != 0 {
				t.Errorf("%d marks left, want none", m)
			}
			if c := r.renumberCheck(t); c != nil {
				t.Errorf("the System screen still says %q", c.Detail)
			}
		})
	}
}

// TestARenumberingTakenBackWithinHalfADayRenamesNothing: renames wait until
// TMDB's new numbering has held (importer.RenumberSettle), so a mistake
// TMDB undoes before then moves no file at all, and its marks go.
func TestARenumberingTakenBackWithinHalfADayRenamesNothing(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 2, 3)
	r.refresh(t, splitPilot())
	if m := r.marks(t); m != 2 {
		t.Fatalf("%d marks after the split, want 2", m)
	}
	if id, _ := r.holds(3); id != r.ids[2] {
		t.Fatalf("after the split S01E03 holds file %d, want old E02's %d", id, r.ids[2])
	}
	r.refresh(t, reordered(nil))
	r.settle(t)
	for _, n := range []int{2, 3} {
		r.wantNamed(t, n, n)
	}
	if m, l := r.marks(t), r.renamedLines(t); m != 0 || l != 0 {
		t.Errorf("%d marks left and %d renamed lines in History, want none of either", m, l)
	}
}

// TestStaleMarksGoWhenTMDBTakesTheChangeBack: with renaming off, the marks
// of a renumbering TMDB later took back used to stay; turning renaming on
// then renamed the files to numbers they no longer had.
func TestStaleMarksGoWhenTMDBTakesTheChangeBack(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, false, 2, 3)
	r.refresh(t, splitPilot())
	r.settle(t)
	r.refresh(t, reordered(nil))
	r.settle(t)
	if m := r.marks(t); m != 0 {
		t.Errorf("%d marks left after TMDB took the split back, want none", m)
	}
	mediaSettings(t, r.w.filmWorld, map[string]any{"renameEpisodes": true})
	r.settle(t)
	for _, n := range []int{2, 3} {
		r.wantNamed(t, n, n)
	}
	if l := r.renamedLines(t); l != 0 {
		t.Errorf("%d renamed lines in History, want none", l)
	}
}

// TestAnEpisodeTMDBDeletesLetsTheRestMoveDown: TMDB deletes a duplicate
// E02, so every later episode moves down one. E02's row, holding nothing,
// held the place and every file ended up one episode off.
func TestAnEpisodeTMDBDeletesLetsTheRestMoveDown(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 3, 4, 5)
	var eps []testfakes.Ep
	for _, e := range reordered(nil) {
		switch {
		case e.Number == 2:
			continue
		case e.Number > 2:
			e.Number--
		}
		eps = append(eps, e)
	}
	r.refresh(t, eps)
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	r.wantNamed(t, 2, 3)
	r.wantNamed(t, 3, 4)
	r.wantNamed(t, 4, 5)
}

// TestADroppedRowAtTheSeasonsEndGivesWay: the season once had a seventh
// episode on TMDB that was later removed (rows TMDB drops are kept). Its
// empty row sat where the last episode had to go after a split, so none
// moved and Part Two was served by The Lamp Room's file.
func TestADroppedRowAtTheSeasonsEndGivesWay(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 2, 3)
	if _, err := r.w.h.app.DB.SQL.Exec(`INSERT INTO episodes (series_id, tmdb_id, season_number, episode_number, title, monitored)
		VALUES (?, 919990007, 1, 7, 'Announced, then removed', 0)`, r.sid); err != nil {
		t.Fatal(err)
	}
	r.refresh(t, splitPilot())
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	r.wantNamed(t, 3, 2)
	r.wantNamed(t, 4, 3)
	if id, _ := r.holds(2); id != 0 {
		t.Errorf("Part Two is served by file %d, want none", id)
	}
}

// TestADroppedEpisodeWithAFileHoldsTheRenumbering: TMDB takes the split
// back after Part Two got a file. That file is Part Two's, not The Lamp
// Room's, so the season can't follow: the moves are held, nothing is saved
// over the rows (each file keeps serving the episode it is, under its name)
// and the System screen says why and what to do. Once Part Two's file is
// gone, the next refresh follows TMDB.
func TestADroppedEpisodeWithAFileHoldsTheRenumbering(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 2, 3)
	r.refresh(t, splitPilot())
	r.settle(t)
	r.wantNamed(t, 3, 2)
	r.wantNamed(t, 4, 3)
	partTwo := placeHeld(t, r.w.filmWorld, r.name(2), "part two", "episode", r.sid,
		`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = 2`, r.sid)

	r.refresh(t, reordered(nil)) // TMDB takes the split back
	r.settle(t)
	title := func(n int) string {
		var s string
		_ = r.w.h.app.DB.SQL.QueryRow(`SELECT title FROM episodes WHERE series_id = ? AND season_number = 1 AND episode_number = ?`, r.sid, n).Scan(&s)
		return s
	}
	if id, _ := r.holds(2); id != partTwo || title(2) != "Slipway (Part Two)" {
		t.Errorf("S01E02 is %q with file %d, want Part Two with its own file %d: its file was given to another episode", title(2), id, partTwo)
	}
	if id, _ := r.holds(3); id != r.ids[2] || title(3) != "The Lamp Room" {
		t.Errorf("S01E03 is %q with file %d, want The Lamp Room with its file %d", title(3), id, r.ids[2])
	}
	r.wantNamed(t, 3, 2)
	r.wantNamed(t, 4, 3)
	c := r.renumberCheck(t)
	if c == nil || !strings.Contains(c.Detail, "S01E02 (Slipway (Part Two)), which TMDB no longer lists, still has a file") ||
		!strings.Contains(c.Detail, "then refresh the series") || c.Href == "" {
		t.Fatalf("the System screen says %+v, want why the renumbering is held and what to do", c)
	}

	// The owner deletes Part Two's file; the disk scan notices.
	if err := os.Remove(r.name(2)); err != nil {
		t.Fatal(err)
	}
	r.w.runJob(t, "disk_scan")
	r.refresh(t, nil)
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	r.wantNamed(t, 2, 2)
	r.wantNamed(t, 3, 3)
	if c := r.renumberCheck(t); c != nil {
		t.Errorf("the System screen still says %q", c.Detail)
	}
}

// TestTwoEpisodesAtOneNumberHoldWithNothingToDelete: TMDB lists two
// episodes at one number (an edit half done). The move is held, the file
// stays on its episode, and the System screen says there's nothing to do,
// where it used to tell the owner to delete what was in the way.
func TestTwoEpisodesAtOneNumberHoldWithNothingToDelete(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true, 2, 3)
	r.refresh(t, reordered(map[int]int{3: 2}))
	r.settle(t)
	r.wantNamed(t, 2, 2)
	r.wantNamed(t, 3, 3)
	c := r.renumberCheck(t)
	if c == nil || !strings.Contains(c.Detail, "TMDB lists another episode at S01E02 too") || !strings.Contains(c.Detail, "nothing to do") ||
		strings.Contains(strings.ToLower(c.Detail), "delete") {
		t.Errorf("the System screen says %+v, want that TMDB has two episodes at one number and there's nothing to do", c)
	}
	r.refresh(t, reordered(nil)) // TMDB finishes the edit
	if c := r.renumberCheck(t); c != nil {
		t.Errorf("the System screen still says %q", c.Detail)
	}
}
