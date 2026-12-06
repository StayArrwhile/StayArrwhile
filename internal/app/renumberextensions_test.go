package app_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
)

// placeAs places S01E<n>'s file with another extension than .mkv.
func (r *renumberWorld) placeAs(t *testing.T, n int, ext string) string {
	t.Helper()
	p := strings.TrimSuffix(r.name(n), ".mkv") + ext
	r.ids[n] = placeHeld(t, r.w.filmWorld, p, fmt.Sprintf("episode file %d", n), "episode", r.sid,
		`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = ?`, r.sid, n)
	return p
}

// named is S01E<n>'s name with an extension.
func (r *renumberWorld) named(n int, ext string) string {
	return strings.TrimSuffix(r.name(n), ".mkv") + ext
}

// TestASeasonOfMixedExtensionsIsRenamedInOneGo: a season of .mp4 and .mkv
// files, as real libraries have, after a split. Each file's new name was
// free as a file name (another extension) but not as a name: "S01E03.mkv"
// is in the way of "S01E03.mp4". The renames were ordered by full name and
// refused by the name, so one file moved a night, and the System screen
// told the owner to move or delete another episode's video. They're now
// ordered by the name, and all go at once.
func TestASeasonOfMixedExtensionsIsRenamedInOneGo(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true)
	exts := map[int]string{2: ".mp4", 3: ".mkv", 4: ".mp4", 5: ".mkv"}
	for _, n := range []int{2, 3, 4, 5} {
		r.placeAs(t, n, exts[n])
	}
	r.refresh(t, splitPilot())
	r.settle(t)
	for _, n := range []int{2, 3, 4, 5} {
		if got, want := contents(r.named(n+1, exts[n])), fmt.Sprintf("episode file %d", n); got != want {
			t.Errorf("%s holds %q, want %q", filepath.Base(r.named(n+1, exts[n])), got, want)
		}
	}
	if c := r.renumberCheck(t); c != nil {
		t.Errorf("the System screen says %q", c.Detail)
	}
	if m := r.marks(t); m != 0 {
		t.Errorf("%d marks left, want none", m)
	}
}

// TestASwapAcrossExtensionsSwapsNames: two episodes swap numbers, one file
// .mp4 and the other .mkv. Never renamed before (each waited for the
// other's name for good); now a loop like any other.
func TestASwapAcrossExtensionsSwapsNames(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true)
	r.placeAs(t, 2, ".mp4")
	r.placeAs(t, 3, ".mkv")
	r.refresh(t, reordered(map[int]int{2: 3, 3: 2}))
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	if got := contents(r.named(3, ".mp4")); got != "episode file 2" {
		t.Errorf("S01E03.mp4 holds %q, want old E02's file", got)
	}
	if got := contents(r.named(2, ".mkv")); got != "episode file 3" {
		t.Errorf("S01E02.mkv holds %q, want old E03's file", got)
	}
	r.noTemporaryNames(t)
	if m := r.marks(t); m != 0 {
		t.Errorf("%d marks left, want none", m)
	}
}

// TestAnotherEpisodesVideoInTheWayIsNeverToBeDeleted: when a file's new
// name is still another episode's video, on record, the System screen says
// whose it is, and never to move or delete it: it goes first when it's
// being renamed too, and otherwise the owner is to look at the series'
// files.
func TestAnotherEpisodesVideoInTheWayIsNeverToBeDeleted(t *testing.T) {
	t.Parallel()
	for _, renamedToo := range []bool{true, false} {
		t.Run(fmt.Sprintf("its own rename waiting=%v", renamedToo), func(t *testing.T) {
			t.Parallel()
			r := newRenumberWorld(t, true)
			r.placeAs(t, 2, ".mp4")
			r.placeAs(t, 3, ".mkv")
			r.refresh(t, splitPilot())
			// Old E03's file isn't renamed this time: its mark is newer
			// (TMDB moved it again), or it has none.
			q := `UPDATE renumbered_files SET marked_at = marked_at + 86400000 WHERE media_file_id = ?`
			if !renamedToo {
				q = `DELETE FROM renumbered_files WHERE media_file_id = ?`
			}
			if _, err := r.w.h.app.DB.SQL.Exec(q, r.ids[3]); err != nil {
				t.Fatal(err)
			}
			r.settle(t)
			if got := contents(r.named(2, ".mp4")); got != "episode file 2" {
				t.Errorf("S01E02.mp4 holds %q, want it kept", got)
			}
			c := r.renumberCheck(t)
			if c == nil {
				t.Fatal("the System screen says nothing")
			}
			if !strings.Contains(c.Detail, "S01E04's file, Undertow - S01E03.mkv,") || strings.Contains(strings.ToLower(c.Detail), "delete") {
				t.Errorf("the System screen says %q: want whose video is in the way, and nothing about deleting it", c.Detail)
			}
		})
	}
}

// TestAFileLeftUnderATemporaryNameGetsARealOne: a loop of three whose last
// step the share refuses leaves the file that stepped aside under its
// temporary name (its old name is taken by then). TMDB then takes the
// reorder back: its episode is back at the numbers its old name said, and
// its mark used to go for that, leaving it under "stayarr-renumbering-…"
// for good, with nothing on the System screen. A file under a temporary
// name now keeps its mark until it has a real name again.
func TestAFileLeftUnderATemporaryNameGetsARealOne(t *testing.T) {
	t.Parallel()
	var refuse atomic.Bool
	refuse.Store(true)
	hook := func(o *app.Options) {
		o.Rename = func(from, to string) error {
			if refuse.Load() && filepath.Base(from) == "Undertow - S01E03.mkv" {
				return errors.New("the share said no")
			}
			return fsx.RenameNoReplace(from, to)
		}
	}
	r := newRenumberWorldWith(t, true, hook, 2, 3, 4)
	r.refresh(t, reordered(map[int]int{4: 2, 2: 3, 3: 4}))
	r.settle(t)
	var aside string
	_ = r.w.h.app.DB.SQL.QueryRow(`SELECT path FROM media_files WHERE id = ?`, r.ids[2]).Scan(&aside)
	if !strings.HasPrefix(filepath.Base(aside), "stayarr-renumbering-") {
		t.Fatalf("old E02's file is on record at %s: the loop was meant to leave it aside", aside)
	}
	if c := r.renumberCheck(t); c == nil || !strings.Contains(c.Detail, "the share said no") {
		t.Errorf("the System screen says %+v, want why", c)
	}
	r.refresh(t, reordered(nil)) // TMDB as it was
	refuse.Store(false)
	if c := r.renumberCheck(t); c == nil {
		t.Errorf("the System screen says nothing while a file is under a temporary name")
	}
	r.settle(t)
	if t.Failed() {
		r.dump(t)
	}
	for _, n := range []int{2, 3, 4} {
		r.wantNamed(t, n, n)
	}
	r.noTemporaryNames(t)
	if m := r.marks(t); m != 0 {
		t.Errorf("%d marks left, want none", m)
	}
}

// TestAStopMidRenameIsFinishedWhateverTheSizeOnRecord: the size on record
// can be older than the file. A stop left the file where it was recorded
// as going, and the size check kept it from being adopted: the record
// named a file that wasn't there for good, and the disk scan, which leaves
// a rename under way alone, couldn't put it right either. Where it was
// recorded as going is trusted now.
func TestAStopMidRenameIsFinishedWhateverTheSizeOnRecord(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, false, 3)
	r.refresh(t, splitPilot())
	db := r.w.h.app.DB.SQL
	if _, err := db.Exec(`UPDATE renumbered_files SET renaming_to = ? WHERE media_file_id = ?`, filepath.ToSlash(r.name(4)), r.ids[3]); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE media_files SET size = size + 1 WHERE id = ?`, r.ids[3]); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(r.name(3), r.name(4)); err != nil {
		t.Fatal(err)
	}
	mediaSettings(t, r.w.filmWorld, map[string]any{"renameEpisodes": true})
	r.settle(t)
	r.w.runJob(t, "disk_scan")
	if id, path := r.holds(4); id != r.ids[3] || filepath.FromSlash(path) != r.name(4) {
		t.Errorf("S01E04 is on record as file %d at %s; its file is at %s", id, filepath.Base(path), filepath.Base(r.name(4)))
	}
	if c := r.renumberCheck(t); c != nil {
		t.Errorf("the System screen still says %q", c.Detail)
	}
}

// otherEpisodesVideoSaid fails unless the System screen names old E03's
// video, S01E04's file, as what's in the way, and says nothing about
// deleting it.
func (r *renumberWorld) otherEpisodesVideoSaid(t *testing.T) {
	t.Helper()
	c := r.renumberCheck(t)
	if c == nil {
		t.Fatal("the System screen says nothing")
	}
	if !strings.Contains(c.Detail, "S01E04's file, Undertow - S01E03.mkv,") || strings.Contains(strings.ToLower(c.Detail), "delete") {
		t.Errorf("the System screen says %q: want whose video is in the way, and nothing about deleting it", c.Detail)
	}
}

// TestARecordInAnotherCaseIsStillAnotherEpisodesVideo: the disks and shares
// libraries sit on ignore case, and a record's folder can be "season 01"
// where the pattern says "Season 01". Looked up by its exact name, the
// video in the way wasn't found on record, and the System screen called
// another episode's video a stranger to move or delete. Records are now
// matched ignoring case.
func TestARecordInAnotherCaseIsStillAnotherEpisodesVideo(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true)
	r.placeAs(t, 2, ".mp4")
	r.placeAs(t, 3, ".mkv")
	db := r.w.h.app.DB.SQL
	if _, err := db.Exec(`UPDATE media_files SET path = replace(path, '/Season 01/', '/season 01/') WHERE id = ?`, r.ids[3]); err != nil {
		t.Fatal(err)
	}
	r.refresh(t, splitPilot())
	// Old E03's file isn't renamed this time (TMDB moved it again since).
	if _, err := db.Exec(`UPDATE renumbered_files SET marked_at = marked_at + 86400000 WHERE media_file_id = ?`, r.ids[3]); err != nil {
		t.Fatal(err)
	}
	r.settle(t)
	if got := contents(r.named(2, ".mp4")); got != "episode file 2" {
		t.Errorf("S01E02.mp4 holds %q, want it kept", got)
	}
	r.otherEpisodesVideoSaid(t)
}

// TestASeasonFolderRecordedInLowerCaseIsNoStranger: the same on a disk that
// ignores case, with the season folder itself "season 01" on disk and on
// record, as a scan of an existing library records it.
func TestASeasonFolderRecordedInLowerCaseIsNoStranger(t *testing.T) {
	t.Parallel()
	r := newRenumberWorld(t, true)
	r.placeAs(t, 2, ".mp4")
	r.placeAs(t, 3, ".mkv")
	lower := filepath.Join(r.root, "season 01")
	if err := os.Rename(r.season, r.season+".x"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(r.season+".x", lower); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(r.season); err != nil {
		t.Skip("this disk tells case apart")
	}
	db := r.w.h.app.DB.SQL
	if _, err := db.Exec(`UPDATE media_files SET path = replace(path, '/Season 01/', '/season 01/')`); err != nil {
		t.Fatal(err)
	}
	r.refresh(t, splitPilot())
	if _, err := db.Exec(`UPDATE renumbered_files SET marked_at = marked_at + 86400000 WHERE media_file_id = ?`, r.ids[3]); err != nil {
		t.Fatal(err)
	}
	r.settle(t)
	r.otherEpisodesVideoSaid(t)
}

// TestAFileAsideWaitingOnRenamingTurnedOffSaysSo: a loop stopped, leaving
// a file under its temporary name, and the owner then turned renaming off.
// That file still goes for its name, which the file it waits on keeps now
// renaming is off; the System screen pointed at that file's own line,
// which renaming off had cleared. It now says to turn renaming back on.
func TestAFileAsideWaitingOnRenamingTurnedOffSaysSo(t *testing.T) {
	t.Parallel()
	var refuse atomic.Bool
	refuse.Store(true)
	hook := func(o *app.Options) {
		o.Rename = func(from, to string) error {
			if refuse.Load() && filepath.Base(from) == "Undertow - S01E03.mkv" {
				return errors.New("the share said no")
			}
			return fsx.RenameNoReplace(from, to)
		}
	}
	r := newRenumberWorldWith(t, true, hook, 2, 3, 4)
	r.refresh(t, reordered(map[int]int{4: 2, 2: 3, 3: 4}))
	r.settle(t)
	mediaSettings(t, r.w.filmWorld, map[string]any{"renameEpisodes": false})
	refuse.Store(false)
	r.settle(t)
	c := r.renumberCheck(t)
	if c == nil || !strings.Contains(c.Detail, "Rename imported episodes is off: turn it back on") {
		t.Errorf("the System screen says %+v, want to turn renaming back on", c)
	}
	mediaSettings(t, r.w.filmWorld, map[string]any{"renameEpisodes": true})
	r.settle(t)
	r.wantNamed(t, 2, 4)
	r.wantNamed(t, 3, 2)
	r.wantNamed(t, 4, 3)
	r.noTemporaryNames(t)
	if c := r.renumberCheck(t); c != nil {
		t.Errorf("the System screen still says %q", c.Detail)
	}
}
