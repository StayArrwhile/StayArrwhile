package downloads

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// What Left in the download folder lists, Remove and Remove all imported
// (and the autopilot's Automatic, every six hours) delete whole. A folder
// is listed as a download's only when it is that download's own entry:
// never a folder that merely holds a download's files, whatever else is in
// it. In temp folders.

// lookAndRemoveAll looks, then removes every imported leftover that may go.
func lookAndRemoveAll(t *testing.T, w *leftWorld) (Leftovers, []Leftover) {
	t.Helper()
	ctx := context.Background()
	found, err := w.s.FindLeftovers(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	removed, _, err := w.s.RemoveImportedLeftovers(ctx, "a person")
	if err != nil {
		t.Fatal(err)
	}
	return found, removed
}

// mustStay fails when any of paths is gone.
func mustStay(t *testing.T, what string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s: %s went: %v", what, p, err)
		}
	}
}

// A folder under the save folder that the client doesn't name now (a
// category since deleted or moved, a "Set location" folder) holds an
// imported download the client let go of, and someone's own file. A
// seeding one-file torrent sits straight in the save folder, so the save
// folder is looked at. The folder isn't the imported download's to take:
// its own folder goes, and the other file stays.
func TestAFolderTheClientDoesntNameIsNeverTakenWhole(t *testing.T) {
	w := newLeftWorld(t)
	save := filepath.Dir(w.cat)
	w.saves(client.Folder{Path: filepath.ToSlash(save), Role: "save"})
	seeding := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	seedFile := filepath.Join(save, seeding, seeding+".mkv")
	file(t, seedFile, 1000)
	libN := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
	file(t, libN, 1000)
	w.download(t, 1, seeding, "imported", 1, seedFile, libN)
	w.fc.items = []client.Item{{ID: "hash" + seeding, OutputPath: filepath.ToSlash(seedFile), State: client.Completed}}

	old := filepath.Join(save, "old-films")
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	one := filepath.Join(old, title, title+".mkv")
	file(t, one, 2000)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 2, title, "imported", 1, one, lib)
	stranger := filepath.Join(old, "holiday-2019.mp4")
	file(t, stranger, 5000)
	touch(t, save, statusNow.Add(-2*time.Hour))

	found, removed := lookAndRemoveAll(t, w)
	for _, l := range found.Items {
		if pathKey(filepath.FromSlash(l.Path)) == pathKey(old) {
			t.Fatalf("the folder holding the download's files is listed: %+v", l)
		}
	}
	if len(removed) != 1 || pathKey(filepath.FromSlash(removed[0].Path)) != pathKey(filepath.Dir(one)) {
		t.Fatalf("removed %+v, want only the download's own folder", removed)
	}
	mustStay(t, "Remove all imported", stranger, seedFile)
}

// When the client can't say which folders it saves into (its categories
// or preferences call failed while the rest answered), its folders aren't
// looked at at all, and the look says so: a category's folder could
// otherwise be taken for a leftover and deleted whole.
func TestAClientThatCantListItsFoldersIsNotLookedAt(t *testing.T) {
	w := newLeftWorld(t)
	save := filepath.Dir(w.cat)
	movies := filepath.Join(save, "movies")
	w.saves(client.Folder{Path: filepath.ToSlash(save), Role: "save"},
		client.Folder{Path: filepath.ToSlash(movies), Role: "category", Category: "films"}).err = errors.New("qBittorrent didn't list its categories")
	top := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	topDir := filepath.Join(save, top)
	file(t, filepath.Join(topDir, top+".mkv"), 1000)
	libN := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
	file(t, libN, 1000)
	w.download(t, 1, top, "imported", 1, topDir, libN)
	w.fc.items = []client.Item{{ID: "hash" + top, OutputPath: filepath.ToSlash(topDir), State: client.Completed}}
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	dir := filepath.Join(movies, title)
	file(t, filepath.Join(dir, title+".mkv"), 2000)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 2, title, "imported", 1, dir, lib)
	stranger := filepath.Join(movies, "holiday-2019.mp4")
	file(t, stranger, 5000)
	touch(t, save, statusNow.Add(-2*time.Hour))

	found, removed := lookAndRemoveAll(t, w)
	if len(found.Items) != 0 || len(removed) != 0 {
		t.Fatalf("listed %+v, removed %+v; want nothing from a client that can't list its folders", found.Items, removed)
	}
	if len(found.Skipped) != 1 || !strings.Contains(found.Skipped[0], "couldn't say which folders it saves into") {
		t.Fatalf("the look says %q", found.Skipped)
	}
	mustStay(t, "Remove all imported", stranger, dir)
}

// A one-file torrent's own folder holds someone's own file, and another
// download sits beside it in the category folder, so that folder is looked
// at. The folder isn't taken as the download's (it holds something not
// named after it), nor handed to it as the folder its file is in: the
// download's file goes, the other file stays, and each is counted once.
func TestAOneFileFolderWithSomeoneElsesFileKeepsIt(t *testing.T) {
	w := newLeftWorld(t)
	w.saves()
	x := filepath.Join(w.cat, "Lanternfall.2023.1080p.WEB-DL.H264-GRP")
	file(t, filepath.Join(x, "Lanternfall.2023.1080p.WEB-DL.H264-GRP.mkv"), 1000)
	libX := filepath.Join(w.lib, "Lanternfall (2023)", "Lanternfall (2023).mkv")
	file(t, libX, 1000)
	w.download(t, 1, "Lanternfall.2023.1080p.WEB-DL.H264-GRP", "imported", 1, x, libX)
	w.fc.items = []client.Item{{ID: "hashX", OutputPath: filepath.ToSlash(x), State: client.Completed}}
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	dir := filepath.Join(w.cat, title)
	one := filepath.Join(dir, title+".mkv")
	file(t, one, 2000)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 2, title, "imported", 1, one, lib)
	stranger := filepath.Join(dir, "holiday-2019.mp4")
	file(t, stranger, 5000)
	touch(t, w.cat, statusNow.Add(-2*time.Hour))

	found, removed := lookAndRemoveAll(t, w)
	if found.Total != 7000 {
		t.Errorf("total %d, want 7000: the file and the other file, once each (%+v)", found.Total, found.Items)
	}
	if len(removed) != 1 || pathKey(filepath.FromSlash(removed[0].Path)) != pathKey(one) {
		t.Fatalf("removed %+v, want only the download's file", removed)
	}
	mustStay(t, "Remove all imported", stranger)
}

// The system's own entries in a one-file torrent's folder (a NAS's @eaDir,
// a Mac's .DS_Store) say nothing about whose it is: the folder is still the
// download's own, listed once and counted once.
func TestTheSystemsOwnEntriesDontKeepTheDoubleListing(t *testing.T) {
	w := newLeftWorld(t)
	w.saves()
	x := filepath.Join(w.cat, "Lanternfall.2023.1080p.WEB-DL.H264-GRP")
	file(t, filepath.Join(x, "Lanternfall.2023.1080p.WEB-DL.H264-GRP.mkv"), 1000)
	libX := filepath.Join(w.lib, "Lanternfall (2023)", "Lanternfall (2023).mkv")
	file(t, libX, 1000)
	w.download(t, 1, "Lanternfall.2023.1080p.WEB-DL.H264-GRP", "imported", 1, x, libX)
	w.fc.items = []client.Item{{ID: "hashX", OutputPath: filepath.ToSlash(x), State: client.Completed}}
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	dir := filepath.Join(w.cat, title)
	one := filepath.Join(dir, title+".mkv")
	file(t, one, 2000)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 2, title, "imported", 1, one, lib)
	file(t, filepath.Join(dir, "@eaDir", title+".mkv", "SYNOVIDEO_VIDEO_SCREENSHOT.jpg"), 10)
	file(t, filepath.Join(dir, ".DS_Store"), 10)
	touch(t, dir, statusNow.Add(-2*time.Hour))
	touch(t, w.cat, statusNow.Add(-2*time.Hour))

	found, err := w.s.FindLeftovers(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Items) != 1 || pathKey(filepath.FromSlash(found.Items[0].Path)) != pathKey(dir) {
		t.Fatalf("leftovers %+v, want the folder once", found.Items)
	}
}

// A short title doesn't make a folder that only starts with it the
// download's own: "Up" and a folder "uploads" the client doesn't name,
// holding the download's file and someone's own files that start with
// "up" too. Only the download's file goes.
func TestAShortTitleNeverTakesAFolderThatOnlyStartsWithIt(t *testing.T) {
	w := newLeftWorld(t)
	save := filepath.Dir(w.cat)
	w.saves(client.Folder{Path: filepath.ToSlash(save), Role: "save"})
	dir := filepath.Join(save, "uploads")
	one := filepath.Join(dir, "Up.2009.1080p.BluRay.x264-GRP.mkv")
	file(t, one, 1000)
	lib := filepath.Join(w.lib, "Up (2009)", "Up (2009).mkv")
	file(t, lib, 1000)
	w.download(t, 1, "Up", "imported", 1, one, lib)
	stranger := filepath.Join(dir, "upcoming-wedding-video.mp4")
	file(t, stranger, 5000)
	touch(t, save, statusNow.Add(-2*time.Hour))

	_, removed := lookAndRemoveAll(t, w)
	if len(removed) != 1 || pathKey(filepath.FromSlash(removed[0].Path)) != pathKey(one) {
		t.Fatalf("removed %+v, want only the download's file", removed)
	}
	mustStay(t, "Remove all imported", stranger)
}

// A look may be minutes old when a leftover is removed, so the removal
// checks again just before it deletes: a file that came into the
// download's own folder since, or a download on its way that writes there
// now, keeps the folder.
func TestRemoveChecksAgainJustBeforeItDeletes(t *testing.T) {
	ctx := context.Background()
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	setup := func(t *testing.T) (*leftWorld, Leftover, string) {
		t.Helper()
		w := newLeftWorld(t)
		w.saves()
		dir := filepath.Join(w.cat, title)
		one := filepath.Join(dir, title+".mkv")
		file(t, one, 2000)
		lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
		file(t, lib, 2000)
		w.download(t, 1, title, "imported", 1, one, lib)
		found, err := w.s.FindLeftovers(ctx, true)
		if err != nil || len(found.Items) != 1 || pathKey(filepath.FromSlash(found.Items[0].Path)) != pathKey(dir) {
			t.Fatalf("leftovers %+v, %v; want the folder", found.Items, err)
		}
		return w, found.Items[0], dir
	}
	t.Run("a file came in since the look", func(t *testing.T) {
		w, l, dir := setup(t)
		stranger := filepath.Join(dir, "holiday-2019.mp4")
		file(t, stranger, 10)
		if err := w.s.removeLeftover(ctx, l, "a person", false); err == nil || !strings.Contains(err.Error(), "holiday-2019.mp4") {
			t.Fatalf("removing the stale leftover: %v, want it kept", err)
		}
		mustStay(t, "Remove", stranger)
	})
	t.Run("a download on its way writes there now", func(t *testing.T) {
		w, l, dir := setup(t)
		w.download(t, 2, title+".1", "downloading", 0.1, dir, "")
		if err := w.s.removeLeftover(ctx, l, "a person", false); err == nil || !strings.Contains(err.Error(), "uses it now") {
			t.Fatalf("removing the stale leftover: %v, want it kept", err)
		}
		mustStay(t, "Remove", dir)
	})
	t.Run("nothing changed", func(t *testing.T) {
		w, l, dir := setup(t)
		if err := w.s.removeLeftover(ctx, l, "a person", false); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the folder is still there: %v", err)
		}
	})
}
