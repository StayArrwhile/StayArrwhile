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

// A download's own folder is the one named after it. A tracker's torrent
// often names its folder with a tag after the title the indexer gave
// ("…-QUAY[TGx]" on 1337x, "…-QUAY-xpost" on usenet), and such a folder
// is still the download's own. Any other name ("Cormorant Tally (2025)
// [1080p] [WEBRip]", "movies" for a title "Movie") may be a folder that
// holds more than the download: it is never removed by itself, by any
// clean-up, and a person may remove it after a confirm that says what is
// in it. In temp folders.

const quay = "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"

func TestReleaseFolderTakesATagAfterTheTitle(t *testing.T) {
	for _, c := range []struct {
		folder, title string
		want          bool
	}{
		{quay, quay, true},
		{quay + ".1", quay, true},
		{quay + " (2)", quay, true},
		{quay + "[TGx]", quay, true},
		{quay + " [rarbg]", quay, true},
		{quay + "-[eztv.re]", quay, true},
		{quay + "-xpost", quay, true},
		{quay + "-AsRequested-xpost", quay, true},
		{quay + "-xpost[TGx]", quay, true},
		{strings.ReplaceAll(quay, ".", " ") + " [TGx]", quay, true},
		{quay + ".PROPER", quay, false},
		{quay + "-x", quay, false},
		{quay + " Extras", quay, false},
		{quay + "[TGx] Extras", quay, false},
		{quay + "[a][b][c][d]", quay, false},
		{quay + "[" + strings.Repeat("x", 33) + "]", quay, false},
		// Words in brackets, and a media server's braces, are no tag.
		{quay + " (another copy)", quay, false},
		{quay + " (Director's Cut)", quay, false},
		{quay + " [do not delete - mine]", quay, false},
		{quay + " {extras}", quay, false},
		{"Dune (2021) {tmdb-438631}", "Dune", false},
		{"Cormorant Tally (2025) [1080p] [WEBRip]", quay, false},
		{"movies", "Movie", false},
		{"uploads", "Up", false},
		{quay, "", false},
	} {
		if got := releaseFolder(c.folder, c.title); got != c.want {
			t.Errorf("releaseFolder(%q, %q) = %v, want %v", c.folder, c.title, got, c.want)
		}
	}
}

// A tag after the title (#6): the folder of a download imported from it,
// named with a tag after the title, many files or one, is the download's
// own: listed as imported, and removed by Remove all imported (and the
// autopilot's Automatic).
func TestATaggedFolderIsTheDownloadsOwn(t *testing.T) {
	for _, c := range []struct{ name, folder, file string }{
		{"a tracker's tag, many files", quay + "[TGx]", quay + ".mkv"},
		{"a poster's repost word, many files", quay + "-xpost", quay + ".mkv"},
		{"a tracker's tag, one file in a folder of its own", quay + "[TGx]", quay + "[TGx].mkv"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newLeftWorld(t)
			w.saves()
			dir := filepath.Join(w.cat, c.folder)
			f := filepath.Join(dir, c.file)
			file(t, f, 2000)
			lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
			file(t, lib, 2000)
			at := dir
			if strings.HasSuffix(c.name, "of its own") {
				at = f // qBittorrent names a one-file torrent by its file
			}
			w.download(t, 1, quay, "imported", 1, at, lib)
			found, removed := lookAndRemoveAll(t, w)
			if l, ok := listedAt(found, dir); !ok || l.Kind != LeftImported || l.DownloadID != 1 || len(found.Items) != 1 {
				t.Fatalf("leftovers %+v, want only the folder, imported", found.Items)
			}
			if len(removed) != 1 {
				t.Fatalf("removed %+v, want the folder", removed)
			}
			if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the folder is still there: %v", err)
			}
		})
	}
}

// Any other name (#6): a download's folder with a name of its own is
// listed as unknown, with the download, why it is unknown and what is in
// it; Remove all imported leaves it, and a person's Remove takes it. When
// its client can't list every folder it saves into, the folder could be
// one of them: it isn't listed, and the look says why.
func TestAFolderWithANameOfItsOwnIsListedAsUnknown(t *testing.T) {
	ctx := context.Background()
	for _, every := range []bool{true, false} {
		w := newLeftWorld(t)
		if every {
			w.saves()
		}
		// Another download beside it, so the category folder is read too.
		x := filepath.Join(w.cat, "Lanternfall.2023.1080p.WEB-DL.H264-GRP")
		file(t, filepath.Join(x, "Lanternfall.2023.1080p.WEB-DL.H264-GRP.mkv"), 1000)
		w.download(t, 2, "Lanternfall.2023.1080p.WEB-DL.H264-GRP", "downloading", 0.5, x, "")
		w.fc.items = []client.Item{{ID: "hashX", OutputPath: filepath.ToSlash(x), State: client.Downloading}}
		dir := filepath.Join(w.cat, "Cormorant Tally (2025) [1080p] [WEBRip]")
		file(t, filepath.Join(dir, "Cormorant.Tally.2025.1080p.WEBRip.mkv"), 2000)
		file(t, filepath.Join(dir, "holiday-2019.mp4"), 500)
		lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
		file(t, lib, 2000)
		w.download(t, 1, quay, "imported", 1, dir, lib)
		touch(t, w.cat, statusNow.Add(-2*time.Hour))

		found, removed := lookAndRemoveAll(t, w)
		l, listed := listedAt(found, dir)
		if len(removed) != 0 {
			t.Fatalf("every folder listed %v: Remove all imported took %+v", every, removed)
		}
		mustStay(t, "Remove all imported", filepath.Join(dir, "holiday-2019.mp4"))
		if !every {
			said := false
			for _, s := range found.Skipped {
				said = said || strings.Contains(s, "Cormorant Tally (2025)") && strings.Contains(s, "isn't named after the download")
			}
			if listed || !said {
				t.Fatalf("a client that can't list its folders: listed %+v, skipped %q", found.Items, found.Skipped)
			}
			continue
		}
		if !listed || l.Kind != LeftUnknown || l.DownloadID != 1 || l.Wait != "" {
			t.Fatalf("leftovers %+v, want the folder listed as unknown, as download 1's", found.Items)
		}
		for _, want := range []string{"isn't the download's (" + quay + ")", "never removed by itself", "Imported",
			"It holds Cormorant.Tally.2025.1080p.WEBRip.mkv and holiday-2019.mp4."} {
			if !strings.Contains(l.Note, want) {
				t.Fatalf("its note %q doesn't say %q", l.Note, want)
			}
		}
		if _, err := w.s.RemoveLeftover(ctx, l.Path); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a person's Remove left it: %v", err)
		}
		mustStay(t, "a person's Remove of another folder", x)
	}
}

// The class: no clean-up removes a folder a download's files are in by
// itself unless it is named after the download (releaseFolder) and nothing
// any client has is in it. Each path that deletes a folder without a
// person's confirm naming it is tried on each shape of an unknown folder
// holding the download's file and someone's own, and on the download's own
// folder holding a file another client seeds: the folder and the other file
// stay. A tagged folder is the control: each path does remove that one, so
// the refusals aren't for want of trying.
func TestNoCleanUpRemovesAnUnknownFolderByItself(t *testing.T) {
	ctx := context.Background()
	type shape struct {
		name, title, folder string
		unknown             bool
		second              bool // another client seeds a file in it
	}
	shapes := []shape{
		{"a name of its own", quay, "Cormorant Tally (2025) [1080p] [WEBRip]", true, false},
		{"a name a short title only starts", "Movie", "movies", true, false},
		{"a word after the title", quay, quay + " Extras", true, false},
		{"its own name, another client's torrent in it", quay, quay, false, true},
		{"a tracker's tag after the title", quay, quay + "[TGx]", false, false},
		{"a poster's repost word after the title", quay, quay + "-xpost", false, false},
	}
	paths := []struct {
		name, protocol, status string
		run                    func(t *testing.T, w *leftWorld)
	}{
		{"Automatic, and Remove all imported", "torrent", "imported", func(t *testing.T, w *leftWorld) {
			w.saves()
			if _, _, err := w.s.RemoveImportedLeftovers(ctx, "the autopilot"); err != nil {
				t.Fatal(err)
			}
		}},
		{"a torrent its client let go of after its import", "torrent", "imported", func(t *testing.T, w *leftWorld) {
			afterImport(t, w)
			d, _ := w.s.DB.Q.GetDownload(ctx, 1)
			w.s.cleanUp(ctx, w.cfg, d, client.Item{}, false, 0)
		}},
		{"a usenet download removed after its import", "usenet", "imported", func(t *testing.T, w *leftWorld) {
			afterImport(t, w)
			d, _ := w.s.DB.Q.GetDownload(ctx, 1)
			w.s.cleanUp(ctx, w.cfg, d, client.Item{ID: d.DownloadID, OutputPath: d.OutputPath, State: client.Completed}, true, 0)
		}},
		{"a person's Remove of a usenet download", "usenet", "completed", func(t *testing.T, w *leftWorld) {
			if err := w.s.Remove(ctx, 1, true, false, false); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, p := range paths {
		for _, sh := range shapes {
			t.Run(p.name+"/"+sh.name, func(t *testing.T) {
				w := newLeftWorld(t)
				dir := filepath.Join(w.cat, sh.folder)
				file(t, filepath.Join(dir, sh.title+".mkv"), 2000)
				stranger := filepath.Join(dir, "holiday-2019.mp4")
				if sh.unknown {
					file(t, stranger, 500)
				}
				if sh.second {
					stranger = filepath.Join(dir, sh.title+".nfo")
					file(t, stranger, 10)
					secondClient(t, w, "Second client").items = []client.Item{{ID: "hashOther", OutputPath: filepath.ToSlash(stranger), State: client.Completed}}
				}
				lib := filepath.Join(w.lib, "A Film (2025)", "A Film (2025).mkv")
				file(t, lib, 2000)
				w.download(t, 1, sh.title, p.status, 1, dir, lib)
				if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET protocol = ? WHERE id = 1`, p.protocol); err != nil {
					t.Fatal(err)
				}
				p.run(t, w)
				_, err := os.Stat(dir)
				switch {
				case sh.unknown || sh.second:
					mustStay(t, p.name, dir, stranger)
				case !errors.Is(err, os.ErrNotExist):
					t.Fatalf("the download's own folder is still there: %v", err)
				}
			})
		}
	}
}

// afterImport turns Remove after import on, and marks download 1 waiting
// for it.
func afterImport(t *testing.T, w *leftWorld) {
	t.Helper()
	if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET remove_completed = 1`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET cleanup = 'waiting' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	cfg, err := w.s.DB.Q.GetDownloadClient(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	w.cfg = cfg
}

// A one-file torrent (#6): one its client let go of after its import (its
// share limit) had its file deleted and its empty folder left behind. The
// folder of its own goes with the file, within the look's bounds; otherwise
// only the file goes, and the folder stays with whatever else is in it.
func TestAOneFileTorrentsFolderGoesWithItsFile(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		tagged bool // the torrent's folder (and file) carry a tracker's tag
		// set makes the world around the download's folder dir; folderGoes
		// says whether the folder goes with the file.
		set        func(t *testing.T, w *leftWorld, dir string)
		folderGoes bool
		keep       []string // more that must stay, relative to the category folder
		file       string   // the torrent's file, when not named as its folder
	}{
		{"its own folder", false, func(t *testing.T, w *leftWorld, dir string) { w.saves() }, true, nil, ""},
		{"its own folder, named with a tracker's tag", true, func(t *testing.T, w *leftWorld, dir string) { w.saves() }, true, nil, ""},
		{"another client has a file in it", false, func(t *testing.T, w *leftWorld, dir string) {
			w.saves()
			nfo := filepath.Join(dir, quay+".nfo")
			file(t, nfo, 10)
			secondClient(t, w, "Second client").items = []client.Item{{ID: "hashOther", OutputPath: filepath.ToSlash(nfo), State: client.Completed}}
		}, false, []string{filepath.Join(quay, quay+".nfo")}, ""},
		// Written while the clients are asked, after they were once read:
		// someone's file, dated as old as the rest (what the folder holds
		// is read last), and a file named after the download, written now
		// (when it last changed is read last).
		{"someone's file is written in it while the clients are asked", false, func(t *testing.T, w *leftWorld, dir string) {
			w.s.clients[w.cfg.ID] = &writingClient{savingClient: w.saves(), write: func() { file(t, filepath.Join(dir, "holiday-2019.mp4"), 10) }}
		}, false, []string{filepath.Join(quay, "holiday-2019.mp4")}, ""},
		{"its own file is written in it while the clients are asked", false, func(t *testing.T, w *leftWorld, dir string) {
			w.s.clients[w.cfg.ID] = &writingClient{savingClient: w.saves(), write: func() {
				if err := os.WriteFile(filepath.Join(dir, quay+".srt"), make([]byte, 10), 0o644); err != nil {
					t.Error(err)
				}
			}}
		}, false, []string{filepath.Join(quay, quay+".srt")}, ""},
		{"a download on its way is named after the folder", true, func(t *testing.T, w *leftWorld, dir string) {
			w.saves()
			w.download(t, 2, quay+"[TGx]", "downloading", 0, "", "") // grabbed, before its first poll
		}, false, nil, quay + ".mkv"},
		{"a folder that only looks like a system's own is in it", false, func(t *testing.T, w *leftWorld, dir string) {
			w.saves()
			file(t, filepath.Join(dir, "._stash", "wedding.mov"), 10)
			touch(t, dir, statusNow.Add(-2*time.Hour))
		}, false, []string{filepath.Join(quay, "._stash", "wedding.mov")}, ""},
		{"someone's file is in it", false, func(t *testing.T, w *leftWorld, dir string) {
			w.saves()
			file(t, filepath.Join(dir, "holiday-2019.mp4"), 10)
		}, false, []string{filepath.Join(quay, "holiday-2019.mp4")}, ""},
		{"the client can't list every folder it saves into", false, func(t *testing.T, w *leftWorld, dir string) {}, false, nil, ""},
		{"it is the client's save folder", false, func(t *testing.T, w *leftWorld, dir string) {
			w.saves(client.Folder{Path: filepath.ToSlash(dir), Role: "save"})
		}, false, nil, ""},
		{"another torrent in the client has a file in it", false, func(t *testing.T, w *leftWorld, dir string) {
			w.saves()
			file(t, filepath.Join(dir, quay+".nfo"), 10)
			w.fc.items = []client.Item{{ID: "hashOther", OutputPath: filepath.ToSlash(filepath.Join(dir, quay+".nfo")), State: client.Completed}}
		}, false, []string{filepath.Join(quay, quay+".nfo")}, ""},
		{"another download's files are in it", false, func(t *testing.T, w *leftWorld, dir string) {
			w.saves()
			other := filepath.Join(dir, quay+".PROPER.mkv")
			file(t, other, 10)
			w.download(t, 2, quay+".PROPER", "imported", 1, other, "")
		}, false, []string{filepath.Join(quay, quay+".PROPER.mkv")}, ""},
		{"something was written in it in the last half hour", false, func(t *testing.T, w *leftWorld, dir string) {
			w.saves()
			srt := filepath.Join(dir, quay+".srt")
			file(t, srt, 10)
			touch(t, srt, statusNow.Add(-time.Minute))
			touch(t, dir, statusNow.Add(-time.Minute))
		}, false, []string{filepath.Join(quay, quay+".srt")}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newLeftWorld(t)
			name := quay
			if c.tagged {
				name += "[TGx]"
			}
			dir := filepath.Join(w.cat, name)
			f := filepath.Join(dir, name+".mkv")
			if c.file != "" {
				f = filepath.Join(dir, c.file)
			}
			file(t, f, 2000)
			lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
			file(t, lib, 2000)
			w.download(t, 1, quay, "imported", 1, f, lib)
			c.set(t, w, dir)
			touch(t, w.cat, statusNow.Add(-2*time.Hour))
			afterImport(t, w)
			d, _ := w.s.DB.Q.GetDownload(ctx, 1)
			w.s.cleanUp(ctx, w.cfg, d, client.Item{}, false, 0)

			if _, err := os.Stat(f); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("its file is still there: %v", err)
			}
			_, err := os.Stat(dir)
			switch {
			case c.folderGoes && !errors.Is(err, os.ErrNotExist):
				t.Fatalf("its folder is still there: %v", err)
			case !c.folderGoes && err != nil:
				t.Fatalf("its folder went: %v", err)
			}
			for _, k := range c.keep {
				mustStay(t, c.name, filepath.Join(w.cat, k))
			}
			if d, _ = w.s.DB.Q.GetDownload(ctx, 1); d.Cleanup != "removed" || !strings.Contains(d.CleanupNote, "StayArrwhile deleted") {
				t.Fatalf("clean-up %q, note %q", d.Cleanup, d.CleanupNote)
			}
		})
	}
	// Deeper than one folder (a folder named after the release, in another):
	// only the file goes, the safe choice.
	w := newLeftWorld(t)
	w.saves()
	deep := filepath.Join(w.cat, quay, quay, quay+".mkv")
	file(t, deep, 2000)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 1, quay, "imported", 1, deep, lib)
	afterImport(t, w)
	d, _ := w.s.DB.Q.GetDownload(ctx, 1)
	w.s.cleanUp(ctx, w.cfg, d, client.Item{}, false, 0)
	if _, err := os.Stat(deep); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("its file is still there: %v", err)
	}
	mustStay(t, "a clean-up of a file nested deeper", filepath.Dir(deep))
}

// What an unknown folder holds is named for Remove's confirm: a few names,
// then how many more; a system's cruft isn't named.
func TestWhatsInAnUnknownFolder(t *testing.T) {
	dir := t.TempDir()
	if got := whatsIn(dir); got != "It's empty." {
		t.Errorf("empty: %q", got)
	}
	file(t, filepath.Join(dir, ".DS_Store"), 1)
	file(t, filepath.Join(dir, "b.mkv"), 1)
	if got := whatsIn(dir); got != "It holds b.mkv." {
		t.Errorf("one: %q", got)
	}
	file(t, filepath.Join(dir, "a.mkv"), 1)
	file(t, filepath.Join(dir, "Extras", "x.mkv"), 1)
	if got := whatsIn(dir); got != "It holds the folder Extras, a.mkv and b.mkv." {
		t.Errorf("three: %q", got)
	}
	for _, n := range []string{"c.mkv", "d.mkv", "e.mkv", "f.mkv"} {
		file(t, filepath.Join(dir, n), 1)
	}
	if got := whatsIn(dir); got != "It holds 7 things: the folder Extras, a.mkv, b.mkv, c.mkv and 3 more." {
		t.Errorf("seven: %q", got)
	}
	if got := whatsIn(filepath.Join(dir, "gone")); !strings.Contains(got, "couldn't be read") {
		t.Errorf("unreadable: %q", got)
	}
	// A system's own files only: never "empty". Folders are always named,
	// a system's own too, and so are folders that only look like one.
	sys := t.TempDir()
	file(t, filepath.Join(sys, "._tax-return.pdf"), 10)
	if got := whatsIn(sys); got != "It holds only a system's own files, such as ._tax-return.pdf." {
		t.Errorf("only a system's own files: %q", got)
	}
	file(t, filepath.Join(sys, "._stash", "wedding.mov"), 10)
	file(t, filepath.Join(sys, "@eaDir", "notes.txt"), 10)
	file(t, filepath.Join(sys, "Thumbs.db", "kept-here.mkv"), 10)
	if got := whatsIn(sys); got != "It holds the folder ._stash, the folder @eaDir and the folder Thumbs.db." {
		t.Errorf("folders that look like a system's own: %q", got)
	}
}

// writingClient is a savingClient that writes a file the first time it is
// asked what it has: someone's file landing while the clients are asked.
type writingClient struct {
	*savingClient
	write func()
}

func (c *writingClient) Items(ctx context.Context, cat string) ([]client.Item, error) {
	if c.write != nil {
		c.write()
		c.write = nil
	}
	return c.savingClient.Items(ctx, cat)
}

// Remove all imported (and Automatic) removes what one look found, one
// after another, so a leftover may change after the look that found it
// quiet: a file named after the download written since keeps it, looked at
// last, just before it goes, and it is counted as kept, not as a failure.
func TestRemoveAllImportedLooksLastAtWhenItChanged(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	w.saves()
	dir := filepath.Join(w.cat, quay)
	file(t, filepath.Join(dir, quay+".mkv"), 2000)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 1, quay, "imported", 1, dir, lib)
	beforeRemoval = func(Leftover) {
		if err := os.WriteFile(filepath.Join(dir, quay+".srt"), make([]byte, 10), 0o644); err != nil {
			t.Error(err)
		}
	}
	defer func() { beforeRemoval = nil }()
	removed, kept, err := w.s.RemoveImportedLeftovers(ctx, "the autopilot")
	if err != nil || len(removed) != 0 || len(kept) != 1 || !strings.Contains(kept[0].KeptWhy, "changed in the last half hour") {
		t.Fatalf("removed %+v, kept %+v, %v; want it kept, saying why", removed, kept, err)
	}
	mustStay(t, "Remove all imported", filepath.Join(dir, quay+".srt"))
}
