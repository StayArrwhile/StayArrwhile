package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// secondClient adds a second download client (id 2, SABnzbd, named name)
// that saves into the world's folders too, and returns its fake.
func secondClient(t *testing.T, w *leftWorld, name string) *listClient {
	t.Helper()
	if _, err := w.s.DB.SQL.Exec(`INSERT INTO download_clients (id, kind, name, host, port, created_at) VALUES (2, 'sabnzbd', ?, '127.0.0.1', 8081, 1)`, name); err != nil {
		t.Fatal(err)
	}
	fc := &listClient{}
	w.s.clients[2] = fc
	return fc
}

// downloadOn records a download of title on client clientID at path, and
// its import of imported when that isn't "".
func downloadOn(t *testing.T, w *leftWorld, clientID, id int64, title, status, path, imported string) {
	t.Helper()
	if _, err := w.s.DB.SQL.Exec(`INSERT INTO downloads (id, client_id, download_id, protocol, item_kind, item_id, title, status, progress, output_path, grabbed_at, updated_at)
		VALUES (?, ?, ?, 'usenet', 'film', ?, ?, ?, 1, ?, 1, 1)`, id, clientID, "job"+title, id, title, status, filepath.ToSlash(path)); err != nil {
		t.Fatal(err)
	}
	if imported != "" {
		data, _ := json.Marshal(map[string]string{"path": filepath.ToSlash(imported)})
		if _, err := w.s.DB.Q.AddHistory(context.Background(), dbgen.AddHistoryParams{At: 2, ItemKind: "film", ItemID: id, Event: "imported",
			SourceTitle: title, DataJson: string(data), DownloadID: &id}); err != nil {
			t.Fatal(err)
		}
	}
}

// listedAt finds the leftover at p.
func listedAt(found Leftovers, p string) (Leftover, bool) {
	for _, l := range found.Items {
		if pathKey(filepath.FromSlash(l.Path)) == pathKey(p) {
			return l, true
		}
	}
	return Leftover{}, false
}

// Two clients save into one folder (qBittorrent's category folder and
// SABnzbd's), and qBittorrent seeds a torrent StayArrwhile has no row for.
// Each client has an imported leftover of its own there, so the folder is
// looked at for both. Whichever client's download led the look there, and
// in either order, what any client still has is never listed, and so never
// removed.
func TestAnotherClientsTorrentInASharedFolderIsNeverListed(t *testing.T) {
	for _, name := range []string{"zSAB (after qBittorrent)", "aSAB (before qBittorrent)"} {
		t.Run(name, func(t *testing.T) {
			w := newLeftWorld(t)
			w.saves()
			secondClient(t, w, name)
			t1 := "Northlight.2024.1080p.BluRay.x264-SPARKS"
			d1 := filepath.Join(w.cat, t1)
			file(t, filepath.Join(d1, t1+".mkv"), 1000)
			file(t, filepath.Join(d1, t1+".nfo"), 10)
			lib1 := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
			file(t, lib1, 1000)
			w.download(t, 1, t1, "imported", 1, d1, lib1)
			t2 := "Lanternfall.2023.1080p.WEB-DL.H264-GRP"
			d2 := filepath.Join(w.cat, t2)
			file(t, filepath.Join(d2, t2+".mkv"), 1000)
			lib2 := filepath.Join(w.lib, "Lanternfall (2023)", "Lanternfall (2023).mkv")
			file(t, lib2, 1000)
			downloadOn(t, w, 2, 2, t2, "imported", d2, lib2)
			manual := filepath.Join(w.cat, "Linux.Distro.2026.x64")
			seeded := filepath.Join(manual, "distro.iso")
			file(t, seeded, 9000)
			w.fc.items = []client.Item{{ID: "manualhash", OutputPath: filepath.ToSlash(manual), State: client.Completed}}
			touch(t, w.cat, statusNow.Add(-2*time.Hour))

			found, removed := lookAndRemoveAll(t, w)
			if l, ok := listedAt(found, manual); ok {
				t.Fatalf("a torrent qBittorrent seeds is listed: %+v", l)
			}
			if len(found.Items) != 2 || len(removed) != 2 {
				t.Fatalf("listed %+v, removed %+v; want the two downloads' own folders", found.Items, removed)
			}
			if _, err := w.s.RemoveLeftover(context.Background(), filepath.ToSlash(manual)); !errors.Is(err, ErrNotLeftover) {
				t.Fatalf("Remove on the seeding torrent: %v", err)
			}
			mustStay(t, "Remove", seeded)
		})
	}
}

// A one-file torrent in a folder of its own whose file isn't named after
// the release (the title is the indexer's, the file the uploader's): the
// folder can't be taken as the download's, but its file is still what the
// download left, so the file is listed (never the folder) and its bytes
// counted once.
func TestAOneFileTorrentWhoseFileHasItsOwnNameIsStillListed(t *testing.T) {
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
	one := filepath.Join(dir, "quay-cormorant.tally.1080p.mkv")
	file(t, one, 2000)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 2, title, "imported", 1, one, lib)
	touch(t, w.cat, statusNow.Add(-2*time.Hour))

	found, err := w.s.FindLeftovers(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}
	l, ok := listedAt(found, one)
	if !ok || l.Kind != LeftImported || l.DownloadID != 2 || found.Total != 2000 {
		t.Fatalf("leftovers %+v (total %d), want the file, imported, 2000 once", found.Items, found.Total)
	}
	if _, ok := listedAt(found, dir); ok {
		t.Fatalf("the folder is listed: %+v", found.Items)
	}
}

// After a refused folder (someone's file in a one-file torrent's folder)
// the download's file goes; once the other file is gone too, the emptied
// folder comes back to the list as the download's, and Remove all
// imported takes it. Whether or not the client can list its folders.
func TestAnEmptiedFolderComesBackToTheList(t *testing.T) {
	for _, lists := range []bool{true, false} {
		ctx := context.Background()
		w := newLeftWorld(t)
		if lists {
			w.saves()
		}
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

		if _, removed := lookAndRemoveAll(t, w); len(removed) != 1 || pathKey(filepath.FromSlash(removed[0].Path)) != pathKey(one) {
			t.Fatalf("lists %v: removed %+v, want only the download's file", lists, removed)
		}
		if err := os.Remove(stranger); err != nil {
			t.Fatal(err)
		}
		touch(t, dir, statusNow.Add(-2*time.Hour))
		found, err := w.s.FindLeftovers(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if l, ok := listedAt(found, dir); !ok || l.Kind != LeftImported || l.DownloadID != 2 {
			t.Fatalf("lists %v: the emptied folder isn't listed as the download's: %+v", lists, found.Items)
		}
		if _, removed := lookAndRemoveAll(t, w); len(removed) != 1 {
			t.Fatalf("lists %v: removed %+v, want the emptied folder", lists, removed)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("lists %v: the emptied folder is still there: %v", lists, err)
		}
	}
}

// The look may be minutes old: just before it deletes, a removal checks
// the download isn't on its way again (its own row, set back to
// downloading) and that its files are still where they were. Then it
// keeps the leftover, says why in words, and Remove all imported counts
// it as kept, not as a failure.
func TestARemovalKeepsWhatChangedSinceTheLook(t *testing.T) {
	ctx := context.Background()
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	setup := func(t *testing.T) (*leftWorld, string) {
		t.Helper()
		w := newLeftWorld(t)
		w.saves()
		dir := filepath.Join(w.cat, title)
		file(t, filepath.Join(dir, title+".mkv"), 2000)
		file(t, filepath.Join(dir, title+".nfo"), 10)
		lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
		file(t, lib, 2000)
		w.download(t, 1, title, "imported", 1, dir, lib)
		return w, dir
	}
	for _, c := range []struct {
		name, change, why string
	}{
		{"its own download is on its way again", `UPDATE downloads SET status = 'downloading' WHERE id = 1`, "is on its way again and uses it now"},
		{"its files are somewhere else now", `UPDATE downloads SET output_path = '/elsewhere/` + title + `' WHERE id = 1`, "files are somewhere else now"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, dir := setup(t)
			beforeRemoval = func(Leftover) {
				if _, err := w.s.DB.SQL.Exec(c.change); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { beforeRemoval = nil })
			removed, kept, err := w.s.RemoveImportedLeftovers(ctx, "a person")
			if err != nil || len(removed) != 0 || len(kept) != 1 || !strings.Contains(kept[0].KeptWhy, c.why) ||
				!strings.HasPrefix(kept[0].Wait, "kept, because ") {
				t.Fatalf("Remove all imported: removed %+v, kept %+v, %v", removed, kept, err)
			}
			mustStay(t, "Remove all imported", dir)
		})
	}
	t.Run("one Remove says it was kept, and why", func(t *testing.T) {
		w, dir := setup(t)
		beforeRemoval = func(Leftover) {
			w.download(t, 2, title+".1", "downloading", 0.1, dir, "")
		}
		t.Cleanup(func() { beforeRemoval = nil })
		_, err := w.s.RemoveLeftover(ctx, filepath.ToSlash(dir))
		var k *KeptError
		if !errors.As(err, &k) || !strings.Contains(err.Error(), "was kept, because") || !strings.Contains(err.Error(), "uses it now; look again") {
			t.Fatalf("Remove: %v, want it kept, saying why", err)
		}
		mustStay(t, "Remove", dir)
	})
}

// What only looks like a system's own entry (a "#notes" file) keeps a
// one-file torrent's folder: the folder isn't the download's, so the file
// goes and the notes stay.
func TestAFileThatOnlyLooksLikeTheSystemsOwnKeepsTheFolder(t *testing.T) {
	w := newLeftWorld(t)
	w.saves()
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	dir := filepath.Join(w.cat, title)
	one := filepath.Join(dir, title+".mkv")
	file(t, one, 2000)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 1, title, "imported", 1, one, lib)
	notes := filepath.Join(dir, "#notes-to-self.txt")
	file(t, notes, 10)
	touch(t, dir, statusNow.Add(-2*time.Hour))

	_, removed := lookAndRemoveAll(t, w)
	if len(removed) != 1 || pathKey(filepath.FromSlash(removed[0].Path)) != pathKey(one) {
		t.Fatalf("removed %+v, want only the download's file", removed)
	}
	mustStay(t, "Remove all imported", notes)
}

// A download whose own recorded path is a folder named after it that also
// holds other downloads' files and someone's own (qBittorrent's "Don't create
// subfolder" layout names the folder; the category has moved since) isn't
// handed that folder: it isn't listed, and the look says so. The other
// downloads' own entries in it are listed as theirs.
func TestAnOwnEntryHoldingOtherDownloadsFilesIsntListed(t *testing.T) {
	for _, seedFolder := range []bool{false, true} {
		w := newLeftWorld(t)
		save := filepath.Dir(w.cat)
		w.saves(client.Folder{Path: filepath.ToSlash(save), Role: "save"})
		seeding := "Northlight.2024.1080p.BluRay.x264-SPARKS"
		seedPath := filepath.Join(save, seeding, seeding+".mkv")
		file(t, seedPath, 1000)
		if seedFolder {
			seedPath = filepath.Dir(seedPath) // a torrent of several files
		}
		libN := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
		file(t, libN, 1000)
		w.download(t, 1, seeding, "imported", 1, seedPath, libN)
		w.fc.items = []client.Item{{ID: "hash" + seeding, OutputPath: filepath.ToSlash(seedPath), State: client.Completed}}
		old := filepath.Join(save, "Saltwater.2022.720p.HDTV") // named after it: the folder is its own by name
		file(t, filepath.Join(old, "saltwater.cd1.mkv"), 700)
		libS := filepath.Join(w.lib, "Saltwater (2022)", "Saltwater (2022).mkv")
		file(t, libS, 700)
		w.download(t, 2, "Saltwater.2022.720p.HDTV", "imported", 1, old, libS)
		title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
		cormorant := filepath.Join(old, title)
		file(t, filepath.Join(cormorant, title+".mkv"), 2000)
		w.download(t, 3, title, "failed", 0.4, cormorant, "")
		stranger := filepath.Join(old, "holiday-2019.mp4")
		file(t, stranger, 5000)
		touch(t, save, statusNow.Add(-2*time.Hour))

		found, removed := lookAndRemoveAll(t, w)
		if _, ok := listedAt(found, old); ok {
			t.Fatalf("seed folder %v: the folder holding other downloads' files is listed: %+v", seedFolder, found.Items)
		}
		if l, ok := listedAt(found, cormorant); !ok || l.DownloadID != 3 || l.Kind != LeftPartial {
			t.Fatalf("seed folder %v: the other download's own folder: %+v", seedFolder, found.Items)
		}
		said := false
		for _, s := range found.Skipped {
			said = said || (strings.Contains(s, "Saltwater.2022.720p.HDTV") && strings.Contains(s, "also holds other downloads' files"))
		}
		if !said {
			t.Fatalf("seed folder %v: the look doesn't say why the folder wasn't listed: %q", seedFolder, found.Skipped)
		}
		if len(removed) != 0 {
			t.Fatalf("seed folder %v: removed %+v", seedFolder, removed)
		}
		mustStay(t, "Remove all imported", stranger, cormorant)
	}
}

// A client turned off (or not answering) may still have torrents in a
// folder another client's look reads. Nothing is ever taken for a
// download's but a known download's own entry, so Remove all imported is
// as before; what is listed as no one's says, in its line and in Remove's
// confirm (the note), that it may be that client's torrent, and the look
// names the client.
func TestAClientThatCouldntBeAskedMakesNoOnesLeftoversSaySo(t *testing.T) {
	for _, off := range []bool{true, false} {
		w := newLeftWorld(t)
		w.saves()
		sab := secondClient(t, w, "SABnzbd")
		if off {
			if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET enabled = 0 WHERE id = 2`); err != nil {
				t.Fatal(err)
			}
		} else {
			w.s.clients[2] = failingClient{sab}
		}
		title := "Northlight.2024.1080p.BluRay.x264-SPARKS"
		dir := filepath.Join(w.cat, title)
		file(t, filepath.Join(dir, title+".mkv"), 1000)
		lib := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
		file(t, lib, 1000)
		w.download(t, 1, title, "imported", 1, dir, lib)
		// SABnzbd's own job in the shared folder, which no one could ask about.
		theirs := filepath.Join(w.cat, "Some.Show.S01.1080p.WEB")
		file(t, filepath.Join(theirs, "episode.mkv"), 3000)
		touch(t, w.cat, statusNow.Add(-2*time.Hour))

		found, removed := lookAndRemoveAll(t, w)
		l, ok := listedAt(found, theirs)
		if !ok || l.Kind != LeftUnknown || !strings.Contains(l.Note, "SABnzbd couldn't be asked what it has, so this may be one of its downloads: check before you remove it.") {
			t.Fatalf("off %v: the other client's job: %+v (listed %+v)", off, l, found.Items)
		}
		if mine, ok := listedAt(found, dir); !ok || mine.Kind != LeftImported || strings.Contains(mine.Note, "couldn't be asked") {
			t.Fatalf("off %v: the known download's own folder: %+v", off, found.Items)
		}
		said := false
		for _, s := range found.Skipped {
			said = said || strings.HasPrefix(s, "SABnzbd couldn't be asked what it has")
		}
		if !said {
			t.Fatalf("off %v: the look doesn't name the client: %q", off, found.Skipped)
		}
		if len(removed) != 1 || pathKey(filepath.FromSlash(removed[0].Path)) != pathKey(dir) {
			t.Fatalf("off %v: removed %+v, want only the known download's own folder", off, removed)
		}
		mustStay(t, "Remove all imported", theirs)
	}
}

// failingClient is a client that can't say what it has.
type failingClient struct{ *listClient }

func (failingClient) Items(context.Context, string) ([]client.Item, error) {
	return nil, errors.New("no answer")
}

// A download's recorded path that is a folder not named after it (a folder
// the client doesn't name now, holding the download's file and someone's
// own) is never taken whole as the download's: Remove all imported leaves
// it. Whether or not another download leads the look to the folder around
// it, it is listed only as unknown, saying what is in it, for a person to
// remove after Remove's confirm (TestAFolderWithANameOfItsOwnIsListedAsUnknown
// has a client that can't list its folders: then it isn't listed at all).
func TestAFolderNotNamedAfterItsDownloadIsNeverTakenWhole(t *testing.T) {
	for _, beside := range []bool{false, true} {
		w := newLeftWorld(t)
		save := filepath.Dir(w.cat)
		w.saves(client.Folder{Path: filepath.ToSlash(save), Role: "save"})
		if beside {
			seeding := "Northlight.2024.1080p.BluRay.x264-SPARKS"
			seedDir := filepath.Join(save, seeding)
			file(t, filepath.Join(seedDir, seeding+".mkv"), 1000)
			libN := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
			file(t, libN, 1000)
			w.download(t, 2, seeding, "imported", 1, seedDir, libN)
			w.fc.items = []client.Item{{ID: "hash" + seeding, OutputPath: filepath.ToSlash(seedDir), State: client.Completed}}
		}
		old := filepath.Join(save, "old-films")
		file(t, filepath.Join(old, "saltwater.cd1.mkv"), 700)
		stranger := filepath.Join(old, "holiday-2019.mp4")
		file(t, stranger, 5000)
		lib := filepath.Join(w.lib, "Saltwater (2022)", "Saltwater (2022).mkv")
		file(t, lib, 700)
		w.download(t, 1, "Saltwater.2022.720p.HDTV", "imported", 1, old, lib)
		touch(t, old, statusNow.Add(-2*time.Hour))
		touch(t, save, statusNow.Add(-2*time.Hour))

		found, removed := lookAndRemoveAll(t, w)
		l, ok := listedAt(found, old)
		if !ok || l.Kind != LeftUnknown || len(removed) != 0 {
			t.Fatalf("beside %v: listed %+v, removed %+v; want the folder listed as unknown and left alone", beside, found.Items, removed)
		}
		if !strings.Contains(l.Note, "isn't the download's") || !strings.Contains(l.Note, "It holds holiday-2019.mp4 and saltwater.cd1.mkv.") {
			t.Fatalf("beside %v: its note doesn't say why it's unknown and what is in it: %q", beside, l.Note)
		}
		mustStay(t, "Remove all imported", stranger)
	}
}

// A usenet client that can't list its folders, with sorting on: every
// episode's job went into the one season folder, so three downloads record
// the same path. The newest was imported; an older one was never imported
// (its file is the only copy); someone put a file there by hand. The season
// folder is no one download's: Remove all imported leaves all of it.
func TestASeasonFolderSeveralJobsShareIsNeverTakenWhole(t *testing.T) {
	w := newLeftWorld(t)
	season := filepath.Join(filepath.Dir(w.cat), "tv", "Harbour Lights", "Season 01")
	e1 := filepath.Join(season, "Harbour Lights - S01E01.mkv")
	e2 := filepath.Join(season, "Harbour Lights - S01E02.mkv")
	e3 := filepath.Join(season, "Harbour Lights - S01E03.mkv")
	hand := filepath.Join(season, "Harbour Lights - S01E00 - Special.mkv")
	for _, f := range []string{e1, e2, e3, hand} {
		file(t, f, 1000)
	}
	lib1 := filepath.Join(w.lib, "Harbour Lights", "Season 01", "Harbour Lights - S01E01.mkv")
	lib3 := filepath.Join(w.lib, "Harbour Lights", "Season 01", "Harbour Lights - S01E03.mkv")
	file(t, lib1, 1000)
	file(t, lib3, 1000)
	w.download(t, 1, "Harbour.Lights.S01E01.1080p.WEB.H264-GRP", "imported", 1, season, lib1)
	w.download(t, 2, "Harbour.Lights.S01E02.1080p.WEB.H264-GRP", "removed", 1, season, "")
	w.download(t, 3, "Harbour.Lights.S01E03.1080p.WEB.H264-GRP", "imported", 1, season, lib3)
	if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET grabbed_at = id`); err != nil {
		t.Fatal(err)
	}
	touch(t, season, statusNow.Add(-2*time.Hour))

	found, removed := lookAndRemoveAll(t, w)
	if _, ok := listedAt(found, season); ok || len(removed) != 0 {
		t.Fatalf("listed %+v, removed %+v; want the season folder left alone", found.Items, removed)
	}
	mustStay(t, "Remove all imported", e1, e2, e3, hand)
}

// The release downloaded again after an import: the newer row's files are
// at the same path, and it was never imported. The older row's import
// doesn't vouch for them: the leftover is what the newer one says (never
// imported), so it is never removed by itself.
func TestANewerDownloadThatWasNeverImportedIsNeverRemovedByItself(t *testing.T) {
	w := newLeftWorld(t)
	w.saves()
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	dir := filepath.Join(w.cat, title)
	file(t, filepath.Join(dir, title+".mkv"), 2000)
	file(t, filepath.Join(dir, title+".nfo"), 10)
	lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
	file(t, lib, 2000)
	w.download(t, 1, title, "imported", 1, dir, lib)
	if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET grabbed_at = 1 WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	w.regrab(t, 2, title, "removed", 1, dir, 9)
	touch(t, w.cat, statusNow.Add(-2*time.Hour))

	found, removed := lookAndRemoveAll(t, w)
	l, ok := listedAt(found, dir)
	if !ok || l.Kind != LeftUnknown || l.DownloadID != 2 || len(removed) != 0 {
		t.Fatalf("listed %+v, removed %+v; want the folder listed as the newer download's, never imported, and kept", found.Items, removed)
	}
	mustStay(t, "Remove all imported", dir)
}
