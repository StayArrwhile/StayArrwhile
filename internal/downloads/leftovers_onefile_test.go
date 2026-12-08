package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// savingClient is a listClient that lists every folder it saves into
// (client.EveryFolder, and client.Folders for Settings).
type savingClient struct {
	*listClient
	folders []client.Folder
	err     error
}

func (c *savingClient) SaveFolders(context.Context) ([]client.Folder, error) { return c.folders, c.err }
func (c *savingClient) DownloadFolders(context.Context) ([]client.Folder, error) {
	return c.folders, c.err
}

// saves makes the world's client list the folders it saves into: the
// folder holding the category folder, as qBittorrent's save path with
// StayArrwhile's categories under it, unless folders are given.
func (w *leftWorld) saves(folders ...client.Folder) *savingClient {
	if len(folders) == 0 {
		folders = []client.Folder{{Path: filepath.ToSlash(filepath.Dir(w.cat)), Role: "save"}}
	}
	c := &savingClient{listClient: w.fc, folders: folders}
	w.s.clients[w.cfg.ID] = c
	return c
}

// A torrent of one file in a folder of its own is one leftover, its folder,
// once the client has let go of it. qBittorrent names that file as the
// torrent's content path, and the look took the torrent's own folder for a
// download folder: it listed the file inside as a leftover of its own,
// beside the folder, so its size counted twice, and removing the file left
// the empty folder listed. With or without another download beside it (the
// category folder looked at, or not), the folder is listed, once, and
// Remove takes it whole.
func TestAOneFileTorrentIsOneLeftover(t *testing.T) {
	for _, beside := range []bool{true, false} {
		ctx := context.Background()
		w := newLeftWorld(t)
		w.saves()
		if beside {
			// Seeding, many files in a folder: the category folder is looked at.
			x := filepath.Join(w.cat, "Lanternfall.2023.1080p.WEB-DL.H264-GRP")
			file(t, filepath.Join(x, "Lanternfall.2023.1080p.WEB-DL.H264-GRP.mkv"), 1000)
			libX := filepath.Join(w.lib, "Lanternfall (2023)", "Lanternfall (2023).mkv")
			file(t, libX, 1000)
			w.download(t, 1, "Lanternfall.2023.1080p.WEB-DL.H264-GRP", "imported", 1, x, libX)
			w.fc.items = []client.Item{{ID: "hashX", OutputPath: filepath.ToSlash(x), State: client.Completed}}
		}
		title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
		dir := filepath.Join(w.cat, title)
		one := filepath.Join(dir, title+".mkv")
		file(t, one, 2000)
		lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
		file(t, lib, 2000)
		w.download(t, 2, title, "imported", 1, one, lib)

		found, err := w.s.FindLeftovers(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(found.Items) != 1 || pathKey(filepath.FromSlash(found.Items[0].Path)) != pathKey(dir) ||
			found.Items[0].Name != title || found.Items[0].Kind != LeftImported || found.Items[0].DownloadID != 2 {
			t.Fatalf("beside another download %v: leftovers %+v, want only the folder %s", beside, found.Items, dir)
		}
		if found.Total != 2000 || found.Imported != 2000 {
			t.Fatalf("beside another download %v: total %d, imported %d, want 2000 once", beside, found.Total, found.Imported)
		}
		if _, err := w.s.RemoveLeftover(ctx, found.Items[0].Path); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("beside another download %v: the folder is still there after its Remove: %v", beside, err)
		}
		if again, err := w.s.FindLeftovers(ctx, true); err != nil || len(again.Items) != 0 {
			t.Fatalf("beside another download %v: after its Remove, leftovers %+v, %v", beside, again.Items, err)
		}
	}
}

// regrab records another row of a download at path, as a grab of the same
// release again does (its own row and hash), grabbed at grabbed.
func (w *leftWorld) regrab(t *testing.T, id int64, title, status string, progress float64, path string, grabbed int64) {
	t.Helper()
	if _, err := w.s.DB.SQL.Exec(`INSERT INTO downloads (id, client_id, download_id, protocol, item_kind, item_id, title, status, progress, output_path, grabbed_at, updated_at)
		VALUES (?, 1, ?, 'torrent', 'film', ?, ?, ?, ?, ?, ?, ?)`, id, fmt.Sprintf("hash%d", id), id, title, status, progress, filepath.ToSlash(path), grabbed, grabbed); err != nil {
		t.Fatal(err)
	}
}

// The same release grabbed again has a row of its own at the same path
// (the older one failed, the newer imported): the folder is still one
// leftover, counted once, and it is what the newer one says. Two
// different releases at one path aren't one: nothing is taken whole, and
// the look says why.
func TestARegrabOfTheSameReleaseIsOneLeftover(t *testing.T) {
	ctx := context.Background()
	title := "Cormorant.Tally.2025.1080p.WEB-DL.DDP5.1.H.264-QUAY"
	for _, same := range []bool{true, false} {
		w := newLeftWorld(t)
		w.saves()
		x := filepath.Join(w.cat, "Lanternfall.2023.1080p.WEB-DL.H264-GRP")
		file(t, filepath.Join(x, "a.mkv"), 1000)
		w.download(t, 1, "Lanternfall.2023.1080p.WEB-DL.H264-GRP", "downloading", 0.5, x, "")
		w.fc.items = []client.Item{{ID: "hashX", OutputPath: filepath.ToSlash(x), State: client.Downloading}}
		dir := filepath.Join(w.cat, title)
		one := filepath.Join(dir, title+".mkv")
		file(t, one, 2000)
		lib := filepath.Join(w.lib, "Cormorant Tally (2025)", "Cormorant Tally (2025).mkv")
		file(t, lib, 2000)
		newer := title
		if !same {
			newer = "Another.Release.2025.1080p.WEB-DL"
		}
		w.regrab(t, 2, title, "failed", 0.4, one, 1)
		w.regrab(t, 3, newer, "imported", 1, one, 9)
		data, _ := json.Marshal(map[string]string{"path": filepath.ToSlash(lib)})
		id := int64(3)
		if _, err := w.s.DB.Q.AddHistory(ctx, dbgen.AddHistoryParams{At: 2, ItemKind: "film", ItemID: 3, Event: "imported",
			SourceTitle: newer, DataJson: string(data), DownloadID: &id}); err != nil {
			t.Fatal(err)
		}
		found, err := w.s.FindLeftovers(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if same {
			if len(found.Items) != 1 || found.Total != 2000 || pathKey(filepath.FromSlash(found.Items[0].Path)) != pathKey(dir) ||
				found.Items[0].Kind != LeftImported || found.Items[0].DownloadID != 3 {
				t.Fatalf("leftovers %+v (total %d), want only the folder, imported as the newer row, 2000 once", found.Items, found.Total)
			}
			continue
		}
		if len(found.Items) != 0 || len(found.Skipped) != 1 || !strings.Contains(found.Skipped[0], "also holds other downloads' files") {
			t.Fatalf("two releases at one path: leftovers %+v, skipped %q; want nothing taken, and why", found.Items, found.Skipped)
		}
	}
}

// Remove all imported never takes a folder holding a file that was never a
// download's: a category's folder under the save folder that the client
// didn't name, with a short title the folder's name starts with ("movies"
// for "Movie"), and someone's own file in it. The save folder is looked
// at too (another download, let go of, sat straight in it), so the folder
// is among what the look sees, and only the download's own file goes.
func TestRemoveAllImportedNeverTakesAFolderWithSomeoneElsesFiles(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	w.saves() // the save folder and StayArrwhile's categories only
	save := filepath.Dir(w.cat)
	top := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	topDir := filepath.Join(save, top)
	file(t, filepath.Join(topDir, top+".mkv"), 1000)
	libN := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
	file(t, libN, 1000)
	w.download(t, 2, top, "imported", 1, topDir, libN)
	catDir := filepath.Join(save, "movies")
	one := filepath.Join(catDir, "Movie.mkv")
	file(t, one, 1000)
	stranger := filepath.Join(catDir, "holiday-2019.mp4")
	file(t, stranger, 5000)
	lib := filepath.Join(w.lib, "Movie (2024)", "Movie (2024).mkv")
	file(t, lib, 1000)
	w.download(t, 1, "Movie", "imported", 1, one, lib)
	touch(t, save, statusNow.Add(-2*time.Hour))
	found, err := w.s.FindLeftovers(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, l := range found.Items {
		got[pathKey(filepath.FromSlash(l.Path))] = l.Kind
	}
	want := map[string]string{pathKey(topDir): LeftImported, pathKey(one): LeftImported, pathKey(stranger): LeftUnknown}
	if len(got) != len(want) {
		t.Fatalf("leftovers %+v, want the two downloads' own entries and the stranger's file", found.Items)
	}
	for k, kind := range want {
		if got[k] != kind {
			t.Fatalf("leftovers %+v: %s should be %s", found.Items, k, kind)
		}
	}
	removed, _, err := w.s.RemoveImportedLeftovers(ctx, "a person")
	if err != nil || len(removed) != 2 {
		t.Fatalf("removed %+v, %v; want the two downloads' own entries", removed, err)
	}
	if _, err := os.Stat(stranger); err != nil {
		t.Fatalf("Remove all imported took a file that was never a download's: %v", err)
	}
	if _, err := os.Stat(one); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the download's own file is still there: %v", err)
	}
}

// A folder a client saves into is never a leftover: the look at the save
// folder (a download sat straight in it) passes over the categories'
// folders, StayArrwhile's and the client's own, so no one can Remove one.
func TestAClientsFoldersAreNeverLeftovers(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	save := filepath.Dir(w.cat)
	movies := filepath.Join(save, "movies")
	w.saves(client.Folder{Path: filepath.ToSlash(save), Role: "save"},
		client.Folder{Path: filepath.ToSlash(movies), Role: "category", Category: "films"})
	file(t, filepath.Join(movies, "holiday-2019.mp4"), 100)
	file(t, filepath.Join(w.cat, "Old.Thing.2001.mkv"), 100)
	title := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	dir := filepath.Join(save, title)
	file(t, filepath.Join(dir, title+".mkv"), 1000)
	lib := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
	file(t, lib, 1000)
	w.download(t, 1, title, "imported", 1, dir, lib)
	found, err := w.s.FindLeftovers(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Items) != 1 || pathKey(filepath.FromSlash(found.Items[0].Path)) != pathKey(dir) {
		t.Fatalf("leftovers %+v, want only %s", found.Items, dir)
	}
	for _, p := range []string{movies, w.cat} {
		if _, err := w.s.RemoveLeftover(ctx, filepath.ToSlash(p)); !errors.Is(err, ErrNotLeftover) {
			t.Fatalf("Remove on the client's folder %s: %v", p, err)
		}
	}
}

// What the look lists is what Remove deletes, so the folder a one-file
// torrent is in is taken as its own only one level up, only when
// everything in it is named after the download, and never when it is (or
// holds) a folder the client saves into, is in or holds a library folder,
// or holds another download's files; nor when the client can't list every
// folder it saves into. Then the download's own entry stays where its
// files are, as before.
func TestOwnEntryTakesOnlyItsOwnFolder(t *testing.T) {
	const title = "Northlight.2024.1080p.BluRay.x264-SPARKS"
	type setup struct {
		local  string          // where the client says the files are
		extra  []string        // other files to make
		others []entryAt       // other downloads' files
		saves  []client.Folder // nil: the default save folder
		silent bool            // the client can't list its folders
		fails  bool            // its answer fails
		cat    string          // the client's films category ("": as it is)
		root   string          // a library root folder to add
	}
	in := func(w *leftWorld, names ...string) string { return filepath.Join(append([]string{w.cat}, names...)...) }
	cases := []struct {
		name string
		set  func(w *leftWorld) setup
		up   bool   // the folder is taken
		why  string // the refusal, when it isn't
	}{
		{"a one-file torrent in its own folder", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv")}
		}, true, ""},
		{"the client can't list its folders", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), silent: true}
		}, false, "didn't say every folder"},
		{"the client's answer fails", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), fails: true}
		}, false, "didn't say every folder"},
		{"the download folder's own name is the release's", func(w *leftWorld) setup {
			save := filepath.Join(filepath.Dir(w.cat), title)
			return setup{local: filepath.Join(save, title+".mkv"), saves: []client.Folder{{Path: filepath.ToSlash(save), Role: "save"}}}
		}, false, "a folder the client saves into"},
		{"a category's folder is named after the release", func(w *leftWorld) setup {
			own := filepath.Join(filepath.Dir(w.cat), "films", title)
			return setup{local: filepath.Join(own, title+".mkv"), saves: []client.Folder{
				{Path: filepath.ToSlash(filepath.Dir(w.cat)), Role: "save"},
				{Path: filepath.ToSlash(own), Role: "category", Category: "films"}}}
		}, false, "a folder the client saves into"},
		{"a short title a category's folder name starts with", func(w *leftWorld) setup {
			movies := filepath.Join(filepath.Dir(w.cat), "movies")
			return setup{local: filepath.Join(movies, "Movie.mkv"), saves: []client.Folder{
				{Path: filepath.ToSlash(filepath.Dir(w.cat)), Role: "save"},
				{Path: filepath.ToSlash(movies), Role: "category", Category: "stayarr-films"}}}
		}, false, "a folder the client saves into"},
		{"StayArrwhile's category is named after the release", func(w *leftWorld) setup {
			return setup{local: filepath.Join(filepath.Dir(w.cat), title, title+".mkv"), cat: title}
		}, false, "a folder the client saves into"},
		{"it holds the client's folder for unfinished downloads", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), saves: []client.Folder{
				{Path: filepath.ToSlash(filepath.Dir(w.cat)), Role: "save"},
				{Path: filepath.ToSlash(in(w, title, "incomplete")), Role: "incomplete"}}}
		}, false, "a folder the client saves into"},
		{"it is in the library", func(w *leftWorld) setup {
			return setup{local: filepath.Join(w.lib, title, title+".mkv")}
		}, false, "the library folder"},
		{"it holds a library folder", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), root: in(w, title, "films")}
		}, false, "the library folder"},
		{"another download's files are in it", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), others: []entryAt{{9, pathKey(in(w, title, "Sample", "sample.mkv")), false, "sample"}}}
		}, false, "another download's files"},
		{"a re-grab's own row at the same path", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), others: []entryAt{{9, pathKey(in(w, title, title+".mkv")), false, normName(title)}}}
		}, true, ""},
		{"another release's row at the same path", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), others: []entryAt{{9, pathKey(in(w, title, title+".mkv")), false, normName("Other.Release.2020")}}}
		}, false, "another download's files"},
		{"a download on its way at the same path", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), others: []entryAt{{9, pathKey(in(w, title, title+".mkv")), true, normName(title)}}}
		}, false, "still on its way"},
		{"another download's files are beside it, not in it", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), others: []entryAt{{9, pathKey(in(w, title+".PROPER", title+".PROPER.mkv")), true, normName(title + ".PROPER")}}}
		}, true, ""},
		{"something not named after the download is in it", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), extra: []string{in(w, title, "holiday-2019.mp4")}}
		}, false, "holiday-2019.mp4"},
		{"its file is named after it, and the rest too", func(w *leftWorld) setup {
			return setup{local: in(w, title, title+".mkv"), extra: []string{in(w, title, title+".nfo")}}
		}, true, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			w := newLeftWorld(t)
			st := c.set(w)
			for _, p := range append([]string{st.local}, st.extra...) {
				file(t, p, 10)
			}
			if st.cat != "" {
				if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET category = ?`, st.cat); err != nil {
					t.Fatal(err)
				}
			}
			if st.root != "" {
				if _, err := w.s.DB.SQL.Exec(`INSERT INTO root_folders (path, kind, created_at) VALUES (?, 'film', 1)`, filepath.ToSlash(st.root)); err != nil {
					t.Fatal(err)
				}
			}
			if !st.silent {
				sc := w.saves(st.saves...)
				if st.fails {
					sc.err = errors.New("no answer")
				}
			}
			cfg, err := w.s.DB.Q.GetDownloadClient(ctx, w.cfg.ID)
			if err != nil {
				t.Fatal(err)
			}
			d := dbgen.Download{ID: 1, Title: title}
			if strings.HasSuffix(st.local, "Movie.mkv") {
				d.Title = "Movie"
			}
			g := w.s.guardFor(ctx, cfg, holders(append(st.others, entryAt{1, pathKey(st.local), false, normName(d.Title)})))
			parent := filepath.Dir(st.local)
			got, why := ownEntry(g, d, st.local), ownRefused(g, d, st.local, parent)
			switch {
			case c.up && (got != parent || why != ""):
				t.Fatalf("own entry %s (refused: %q), want the folder %s", got, why, parent)
			case !c.up && got != st.local:
				t.Fatalf("own entry %s, want the files' own path %s", got, st.local)
			case !c.up && !strings.Contains(why, c.why):
				t.Fatalf("refused %q, want %q", why, c.why)
			}
		})
	}
	ctx := context.Background()
	w := newLeftWorld(t)
	w.saves()
	cfg, err := w.s.DB.Q.GetDownloadClient(ctx, w.cfg.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Nested deeper than one folder (a folder named after the release, in
	// another): no folder is taken; the file is the entry, the safe choice.
	deep := in(w, title, title, title+".mkv")
	file(t, deep, 10)
	g := w.s.guardFor(ctx, cfg, holders([]entryAt{{1, pathKey(deep), false, normName(title)}}))
	if got := ownEntry(g, dbgen.Download{ID: 1, Title: title}, deep); got != deep {
		t.Fatalf("own entry %s, want the file itself: %s", got, deep)
	}
	// A folder only a second copy's number or a tag longer is still the
	// release's; one whose name only starts with the title isn't.
	for name, want := range map[string]bool{title + ".1": true, title + ".12": true, title + "[TGx]": true, title + "-xpost": true,
		title + ".PROPER": false, title + "-x": false, title + " Extras": false} {
		local := in(w, name, title+".mkv")
		file(t, local, 10)
		g := w.s.guardFor(ctx, cfg, holders([]entryAt{{1, pathKey(local), false, normName(title)}}))
		if got := ownEntry(g, dbgen.Download{ID: 1, Title: title}, local) == filepath.Dir(local); got != want {
			t.Errorf("the folder %s taken: %v, want %v", name, got, want)
		}
	}
	// A file not named after the release stays itself.
	other := in(w, title, "movie.mkv")
	if got := ownEntry(g, dbgen.Download{ID: 1, Title: title}, other); got != other {
		t.Fatalf("own entry %s, want %s", got, other)
	}
}

// Through the look, what can't be one download's own folder is never
// listed as one, so Remove never deletes it: the client's save folder named
// after the release, and a folder two downloads of the same release share
// (one let go of, one still downloading).
func TestTheLookNeverListsAFolderThatIsntTheDownloadsOwn(t *testing.T) {
	const title = "Northlight.2024.1080p.BluRay.x264-SPARKS"
	t.Run("the save folder named after the release", func(t *testing.T) {
		ctx := context.Background()
		w := newLeftWorld(t)
		save := filepath.Join(filepath.Dir(w.cat), title)
		w.saves(client.Folder{Path: filepath.ToSlash(save), Role: "save"})
		one := filepath.Join(save, title+".mkv")
		file(t, one, 1000)
		lib := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
		file(t, lib, 1000)
		w.download(t, 1, title, "imported", 1, one, lib)
		found, err := w.s.FindLeftovers(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range found.Items {
			if pathKey(filepath.FromSlash(l.Path)) == pathKey(save) {
				t.Fatalf("the save folder is listed: %+v", l)
			}
		}
		if _, err := w.s.RemoveLeftover(ctx, filepath.ToSlash(save)); !errors.Is(err, ErrNotLeftover) {
			t.Fatalf("Remove on the save folder: %v", err)
		}
		if _, err := os.Stat(save); err != nil {
			t.Fatalf("the save folder went: %v", err)
		}
	})
	t.Run("two downloads of the release share its folder", func(t *testing.T) {
		ctx := context.Background()
		w := newLeftWorld(t)
		w.saves()
		dir := filepath.Join(w.cat, title)
		one := filepath.Join(dir, title+".mkv")
		file(t, one, 1000)
		lib := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
		file(t, lib, 1000)
		w.download(t, 1, title, "imported", 1, one, lib)
		w.download(t, 2, title+".2", "downloading", 0.5, one, "")
		w.fc.items = []client.Item{{ID: "hash" + title + ".2", OutputPath: filepath.ToSlash(one), State: client.Downloading}}
		found, err := w.s.FindLeftovers(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(found.Items) != 0 {
			t.Fatalf("leftovers %+v, want none: the second download uses the folder", found.Items)
		}
		if _, err := w.s.RemoveLeftover(ctx, filepath.ToSlash(dir)); !errors.Is(err, ErrNotLeftover) {
			t.Fatalf("Remove on the shared folder: %v", err)
		}
		if _, err := os.Stat(one); err != nil {
			t.Fatalf("the shared file went: %v", err)
		}
	})
}
