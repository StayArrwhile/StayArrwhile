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

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// listClient is a download client that lists the items it is given, and
// remembers what it was asked to remove ("hash" or "hash+files").
type listClient struct {
	items   []client.Item
	removed []string
}

func (c *listClient) Test(context.Context) (string, error)                 { return "fake", nil }
func (c *listClient) Add(context.Context, client.Add) (string, error)      { return "", nil }
func (c *listClient) Items(context.Context, string) ([]client.Item, error) { return c.items, nil }
func (c *listClient) Remove(_ context.Context, id string, withFiles bool) error {
	if withFiles {
		id += "+files"
	}
	c.removed = append(c.removed, id)
	return nil
}
func (c *listClient) SetPaused(context.Context, string, bool) error { return nil }

// leftWorld is a download folder and a library, with StayArrwhile's
// downloads in them.
type leftWorld struct {
	s        *Service
	cfg      dbgen.DownloadClient
	fc       *listClient
	cat, lib string
}

func newLeftWorld(t *testing.T) *leftWorld {
	t.Helper()
	s, cfg, _ := statusWorld(t, "imported")
	dir := t.TempDir()
	w := &leftWorld{s: s, cfg: cfg, fc: &listClient{}, cat: filepath.Join(dir, "downloads", "stayarr-films"), lib: filepath.Join(dir, "media", "films")}
	s.clients[cfg.ID] = w.fc
	for _, p := range []string{w.cat, w.lib} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.DB.SQL.Exec(`INSERT INTO root_folders (path, kind, created_at) VALUES (?, 'film', 1)`, filepath.ToSlash(w.lib)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.SQL.Exec(`DELETE FROM downloads`); err != nil {
		t.Fatal(err)
	}
	return w
}

// file writes a file of n bytes; it and its folder last changed two hours
// before the service's clock (a download long finished).
func file(t *testing.T, p string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
	touch(t, p, statusNow.Add(-2*time.Hour))
	touch(t, filepath.Dir(p), statusNow.Add(-2*time.Hour))
}

// touch sets a file's (or folder's) last change.
func touch(t *testing.T, p string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// download records a download of title at path, and its import of
// imported (a library file) when that isn't "".
func (w *leftWorld) download(t *testing.T, id int64, title, status string, progress float64, path, imported string) {
	t.Helper()
	if _, err := w.s.DB.SQL.Exec(`INSERT INTO downloads (id, client_id, download_id, protocol, item_kind, item_id, title, status, progress, output_path, grabbed_at, updated_at)
		VALUES (?, 1, ?, 'torrent', 'film', ?, ?, ?, ?, ?, 1, 1)`, id, "hash"+title, id, title, status, progress, filepath.ToSlash(path)); err != nil {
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

// TestLeftInTheDownloadFolder is item 124: qBittorrent's share limit
// removed torrents by itself, so their files stayed in the download folder
// for ever. The look lists what no download in the client matches: an
// imported one (safe to remove), a partial one, one whose library file is
// gone (kept: it may be the only copy) and a folder it knows nothing of.
// Remove all imported deletes only the first; the rest go one at a time,
// by a person.
func TestLeftInTheDownloadFolder(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	// Imported; the library has its own copy.
	nl := filepath.Join(w.cat, "Northlight.2024.1080p.BluRay.x264-SPARKS")
	file(t, filepath.Join(nl, "Northlight.2024.1080p.BluRay.x264-SPARKS.mkv"), 3000)
	file(t, filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv"), 3000)
	w.download(t, 1, "Northlight.2024.1080p.BluRay.x264-SPARKS", "imported", 1, nl, filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv"))
	// A season pack the client dropped before it finished.
	lf := filepath.Join(w.cat, "Lanternfall.2023.2160p.WEB-DL")
	file(t, filepath.Join(lf, "Lanternfall.2023.2160p.WEB-DL.mkv.!qB"), 2000)
	w.download(t, 2, "Lanternfall.2023.2160p.WEB-DL", "failed", 0.4, lf, "")
	// Imported, but its library file was deleted since.
	tc := filepath.Join(w.cat, "Tinplate.Coble.2024.1080p.WEB-DL")
	file(t, filepath.Join(tc, "Tinplate.Coble.2024.1080p.WEB-DL.mkv"), 1000)
	w.download(t, 3, "Tinplate.Coble.2024.1080p.WEB-DL", "imported", 1, tc, filepath.Join(w.lib, "Tinplate Coble (2024)", "Tinplate Coble (2024).mkv"))
	// Still downloading, and a finished one still seeding: the client has
	// both.
	hl := filepath.Join(w.cat, "Harbour.Lights.2025.1080p.WEB-DL")
	file(t, filepath.Join(hl, "Harbour.Lights.2025.1080p.WEB-DL.mkv"), 500)
	w.download(t, 4, "Harbour.Lights.2025.1080p.WEB-DL", "downloading", 0.5, hl, "")
	sw := filepath.Join(w.cat, "Saltwater.2022.720p.HDTV.mkv")
	file(t, sw, 700)
	file(t, filepath.Join(w.lib, "Saltwater (2022)", "Saltwater (2022).mkv"), 700)
	w.download(t, 5, "Saltwater.2022.720p.HDTV", "imported", 1, sw, filepath.Join(w.lib, "Saltwater (2022)", "Saltwater (2022).mkv"))
	w.fc.items = []client.Item{{ID: "hash4", OutputPath: filepath.ToSlash(hl)}, {ID: "hash5", OutputPath: filepath.ToSlash(sw)}}
	// The owner's own folder, and the system's.
	file(t, filepath.Join(w.cat, "Holiday Videos", "beach.mp4"), 100)
	file(t, filepath.Join(w.cat, ".DS_Store"), 10)

	found, err := w.s.FindLeftovers(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, l := range found.Items {
		got = append(got, l.Kind+" "+l.Name)
	}
	want := "imported Northlight.2024.1080p.BluRay.x264-SPARKS|partial Lanternfall.2023.2160p.WEB-DL|unknown Tinplate.Coble.2024.1080p.WEB-DL|unknown Holiday Videos"
	if strings.Join(got, "|") != want {
		t.Fatalf("leftovers =\n%s\nwant\n%s", strings.Join(got, "|"), want)
	}
	if found.Total != 3000+2000+1000+100 || found.Imported != 3000 || len(found.Skipped) != 0 {
		t.Fatalf("total %d, imported %d, skipped %v", found.Total, found.Imported, found.Skipped)
	}
	if n := found.Items[2].Note; !strings.Contains(n, "may be the only copy") {
		t.Fatalf("the imported one whose library file is gone says %q", n)
	}

	// Remove all imported: only Northlight goes, and its download says so.
	removed, _, err := w.s.RemoveImportedLeftovers(ctx, "a person")
	if err != nil || len(removed) != 1 || removed[0].DownloadID != 1 {
		t.Fatalf("removed %+v, %v", removed, err)
	}
	for _, p := range []string{lf, tc, hl, sw, filepath.Join(w.cat, "Holiday Videos")} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s was deleted: %v", p, err)
		}
	}
	if _, err := os.Stat(nl); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the imported leftover is still there: %v", err)
	}
	d, _ := w.s.DB.Q.GetDownload(ctx, 1)
	h, _ := w.s.DB.Q.HistoryForDownload(ctx, &d.ID)
	if !strings.Contains(d.CleanupNote, "were deleted") || len(h) != 1 || !strings.Contains(h[0].DataJson, `"cleanup":`) {
		t.Fatalf("clean-up note %q, history %+v", d.CleanupNote, h)
	}

	// A person may remove an unknown one; what the client has never goes.
	if _, err := w.s.RemoveLeftover(ctx, filepath.ToSlash(filepath.Join(w.cat, "Holiday Videos"))); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.RemoveLeftover(ctx, filepath.ToSlash(hl)); !errors.Is(err, ErrNotLeftover) {
		t.Fatalf("removing a download the client has: %v", err)
	}
	if _, err := os.Stat(hl); err != nil {
		t.Fatal(err)
	}
}

// TestLeftoversSkipAClientItCantAsk: when the client can't say what it
// has, nothing in its folders is a leftover.
func TestLeftoversSkipAClientItCantAsk(t *testing.T) {
	w := newLeftWorld(t)
	nl := filepath.Join(w.cat, "Northlight.2024.1080p.BluRay.x264-SPARKS")
	file(t, filepath.Join(nl, "a.mkv"), 10)
	w.download(t, 1, "Northlight.2024.1080p.BluRay.x264-SPARKS", "imported", 1, nl, "")
	if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET enabled = 0`); err != nil {
		t.Fatal(err)
	}
	found, err := w.s.FindLeftovers(context.Background(), true)
	// Its folders weren't looked at, and anything another client's look
	// lists as no one's may be one of its torrents.
	if err != nil || len(found.Items) != 0 || len(found.Skipped) != 2 ||
		!strings.Contains(found.Skipped[0], "turned off") || !strings.Contains(found.Skipped[1], "couldn't be asked what it has") {
		t.Fatalf("found %+v, %v", found, err)
	}
}

// TestDroppedAfterImportLeavesNothing is item 124: an imported download
// waiting to be removed once it has seeded, which the client removed by
// itself (only the torrent), has its folder deleted by StayArrwhile, with
// the same guards; one whose library file is gone keeps its folder.
func TestDroppedAfterImportLeavesNothing(t *testing.T) {
	ctx := context.Background()
	for _, keep := range []bool{false, true} {
		w := newLeftWorld(t)
		if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET remove_completed = 1`); err != nil {
			t.Fatal(err)
		}
		cfg, _ := w.s.DB.Q.GetDownloadClient(ctx, 1)
		nl := filepath.Join(w.cat, "Northlight.2024.1080p.BluRay.x264-SPARKS")
		file(t, filepath.Join(nl, "Northlight.2024.1080p.BluRay.x264-SPARKS.mkv"), 3000)
		lib := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
		if !keep {
			file(t, lib, 3000)
		}
		w.download(t, 1, "Northlight.2024.1080p.BluRay.x264-SPARKS", "imported", 1, nl, lib)
		if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET cleanup = 'waiting'`); err != nil {
			t.Fatal(err)
		}
		d, _ := w.s.DB.Q.GetDownload(ctx, 1)
		w.s.cleanUp(ctx, cfg, d, client.Item{}, false, 0)
		d, _ = w.s.DB.Q.GetDownload(ctx, 1)
		_, err := os.Stat(nl)
		switch {
		case !keep && (!errors.Is(err, os.ErrNotExist) || !strings.Contains(d.CleanupNote, "StayArrwhile deleted the folder "+filepath.ToSlash(nl)+", which it had left behind")):
			t.Fatalf("the folder it left: %v, note %q", err, d.CleanupNote)
		case keep && (err != nil || !strings.Contains(d.CleanupNote, "may be the only copy")):
			t.Fatalf("a download whose library file is gone: %v, note %q", err, d.CleanupNote)
		}
		if d.Cleanup != "removed" {
			t.Fatalf("cleanup = %q", d.Cleanup)
		}
	}
}

// TestASecondCopyKeepsItsFolder is the order of events behind the v0.4.3
// media run's "No audio files": download A of a release was imported and
// its client let go of it, its folder still in the download folder; then
// the same release was grabbed again as B, into the same folder, and a
// clean-up ran while B was being written. Whichever clean-up runs, B's
// folder stays:
//   - the leftovers' look (Automatic, or Remove all imported) doesn't take
//     B's folder for A's, even before B's first poll says where it is;
//   - A's own clean-up, when its client dropped A (item 124), keeps the
//     folder B uses;
//   - A's clean-up through its client asks for the torrent only, not its
//     files, while B shares them;
//   - a folder that changed in the last half hour is left by the look,
//     whatever it belongs to, until it has been quiet that long.
func TestASecondCopyKeepsItsFolder(t *testing.T) {
	ctx := context.Background()
	const name = "The_Northern_Arc-Copper_Wire_Hymns-CD-FLAC-2018-GRP"
	world := func(t *testing.T) (*leftWorld, string) {
		t.Helper()
		w := newLeftWorld(t)
		p := filepath.Join(w.cat, name)
		file(t, filepath.Join(p, "01 - Copper Wire.flac"), 3000)
		lib := filepath.Join(w.lib, "The Northern Arc", "Copper Wire Hymns (2018)", "01 - Copper Wire.flac")
		file(t, lib, 3000)
		w.download(t, 1, name, "imported", 1, p, lib) // A, gone from its client
		// B: the same release again, grabbed a minute ago. Its first poll
		// hasn't said where its files are, and the client doesn't list it
		// yet (a magnet still fetching its metadata).
		if _, err := w.s.DB.SQL.Exec(`INSERT INTO downloads (id, client_id, download_id, protocol, item_kind, item_id, title, status, progress, output_path, grabbed_at, updated_at)
			VALUES (2, 1, 'hashB', 'torrent', 'film', 1, ?, 'downloading', 0.1, '', 2, 2)`, name); err != nil {
			t.Fatal(err)
		}
		file(t, filepath.Join(p, "02 - Hymn for the Substation.flac"), 500)
		touch(t, filepath.Join(p, "02 - Hymn for the Substation.flac"), statusNow.Add(-time.Minute))
		return w, p
	}
	survives := func(t *testing.T, p, after string) {
		t.Helper()
		for _, f := range []string{"01 - Copper Wire.flac", "02 - Hymn for the Substation.flac"} {
			if _, err := os.Stat(filepath.Join(p, f)); err != nil {
				t.Fatalf("after %s, B's %s is gone: %v", after, f, err)
			}
		}
	}

	// Each in-use case first lets half an hour pass with B still on its
	// way (stalled, say), so only B's own record can keep its folder.
	t.Run("the leftovers' look", func(t *testing.T) {
		w, p := world(t)
		w.s.Clock.(*clock.Fake).Advance(31 * time.Minute)
		found, err := w.s.FindLeftovers(ctx, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range found.Items {
			if l.Kind == LeftImported {
				t.Fatalf("B's folder is listed as A's imported leftover: %+v", l)
			}
		}
		if _, _, err := w.s.RemoveImportedLeftovers(ctx, "the autopilot"); err != nil {
			t.Fatal(err)
		}
		survives(t, p, "the autopilot's clean-up")
	})

	t.Run("a folder changed in the last half hour", func(t *testing.T) {
		// No other download names it, but something wrote to it a minute
		// ago: the look waits until it has been quiet for half an hour.
		w, p := world(t)
		if _, err := w.s.DB.SQL.Exec(`DELETE FROM downloads WHERE id = 2`); err != nil {
			t.Fatal(err)
		}
		if removed, _, err := w.s.RemoveImportedLeftovers(ctx, "the autopilot"); err != nil || len(removed) != 0 {
			t.Fatalf("removed %+v, %v", removed, err)
		}
		survives(t, p, "a clean-up a minute after the last write")
		w.s.Clock.(*clock.Fake).Advance(31 * time.Minute)
		if removed, _, err := w.s.RemoveImportedLeftovers(ctx, "the autopilot"); err != nil || len(removed) != 1 || removed[0].DownloadID != 1 {
			t.Fatalf("after half an hour's quiet: removed %+v, %v", removed, err)
		}
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("A's quiet leftover is still there: %v", err)
		}
	})

	t.Run("A dropped by its client", func(t *testing.T) {
		w, p := world(t)
		if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET remove_completed = 1`); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET cleanup = 'waiting' WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
		cfg, _ := w.s.DB.Q.GetDownloadClient(ctx, 1)
		a, _ := w.s.DB.Q.GetDownload(ctx, 1)
		w.s.Clock.(*clock.Fake).Advance(31 * time.Minute)
		w.s.cleanUp(ctx, cfg, a, client.Item{}, false, 0)
		survives(t, p, "A's clean-up (its client dropped it)")
		a, _ = w.s.DB.Q.GetDownload(ctx, 1)
		if !strings.Contains(a.CleanupNote, "the download "+name+" uses it now") {
			t.Fatalf("A's note doesn't name the download using its folder: %q", a.CleanupNote)
		}
	})

	t.Run("A removed through its client", func(t *testing.T) {
		w, p := world(t)
		if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET remove_completed = 1`); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET cleanup = 'waiting' WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
		cfg, _ := w.s.DB.Q.GetDownloadClient(ctx, 1)
		a, _ := w.s.DB.Q.GetDownload(ctx, 1)
		w.fc.items = []client.Item{{ID: a.DownloadID, OutputPath: filepath.ToSlash(p), SeedingDone: true}}
		w.s.cleanUp(ctx, cfg, a, w.fc.items[0], true, 0)
		if strings.Join(w.fc.removed, ",") != a.DownloadID {
			t.Fatalf("asked the client to remove %v, want A's torrent only (%s)", w.fc.removed, a.DownloadID)
		}
		survives(t, p, "A's removal through its client")
		if a, _ = w.s.DB.Q.GetDownload(ctx, 1); !strings.Contains(a.CleanupNote, "the download "+name+" uses the same folder") {
			t.Fatalf("A's note: %q", a.CleanupNote)
		}
	})

	t.Run("the same torrent grabbed again", func(t *testing.T) {
		// The order the v0.4.3 media run met: A imported and still seeding,
		// its clean-up waiting; B grabs the same torrent, so A's hash is
		// freed for it (A becomes "<hash>#1"); the client already had the
		// files, so B finished and imported at once, from files written
		// long ago. A's next clean-up doesn't find "<hash>#1" in the client:
		// that is the hand-over, not the client dropping A.
		w, p := world(t)
		if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET remove_completed = 1`); err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET cleanup = 'waiting' WHERE id = 1`); err != nil {
			t.Fatal(err)
		}
		cfg, _ := w.s.DB.Q.GetDownloadClient(ctx, 1)
		a, _ := w.s.DB.Q.GetDownload(ctx, 1)
		hash := a.DownloadID
		if n, err := w.s.DB.Q.FreeDownloadHash(ctx, dbgen.FreeDownloadHashParams{ClientID: 1, DownloadID: hash}); err != nil || n != 1 {
			t.Fatalf("free A's hash: %d, %v", n, err)
		}
		if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET download_id = ?, status = 'imported', output_path = ?, cleanup = 'waiting' WHERE id = 2`, hash, p); err != nil {
			t.Fatal(err)
		}
		touch(t, filepath.Join(p, "02 - Hymn for the Substation.flac"), statusNow.Add(-2*time.Hour))
		touch(t, p, statusNow.Add(-2*time.Hour))
		w.fc.items = []client.Item{{ID: hash, OutputPath: filepath.ToSlash(p)}} // B, seeding
		w.s.cleanUp(ctx, cfg, a, client.Item{}, false, 0)                       // the poll looked A up by its old id: stale
		survives(t, p, "A's clean-up after its hash went to B")
		if len(w.fc.removed) != 0 {
			t.Fatalf("asked the client to remove %v; B's torrent is B's", w.fc.removed)
		}
		if a, _ = w.s.DB.Q.GetDownload(ctx, 1); a.Cleanup != "" || !strings.Contains(a.CleanupNote, "grabbed again") {
			t.Fatalf("A's clean-up: %q, %q", a.Cleanup, a.CleanupNote)
		}
	})
}

// Item 157 D-4: "Left in the download folder" matched a folder to the
// client only by its exact path, so a seeding one-file torrent in a folder
// (qBittorrent's content_path is the file, Name/Name.mkv) was listed as no
// one's, and Remove deleted the data it seeds. Class: every clean-up that
// deletes, here what the list offers to remove. A folder is the client's
// when an item's files are at it, inside it or around it (itemAt, as D-2's
// clean-up asks); a download whose files are inside it says what it is;
// SABnzbd's _UNPACK_ folder is never anyone's leftover. In temp folders.
func TestALeftoverIsNeverAFolderTheClientUses(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	// X: many files in a folder, imported, seeding: its parent, the
	// category folder, is looked at.
	x := filepath.Join(w.cat, "Lanternfall.2023.1080p.WEB-DL.H264-GRP")
	file(t, filepath.Join(x, "Lanternfall.2023.1080p.WEB-DL.H264-GRP.mkv"), 1000)
	libX := filepath.Join(w.lib, "Lanternfall (2023)", "Lanternfall (2023).mkv")
	file(t, libX, 1000)
	w.download(t, 1, "Lanternfall.2023.1080p.WEB-DL.H264-GRP", "imported", 1, x, libX)
	// Y: one file in a folder, imported, seeding: the client names the file.
	yDir := filepath.Join(w.cat, "Northlight.2024.1080p.WEB-DL.H264-GRP")
	yFile := filepath.Join(yDir, "Northlight.2024.1080p.WEB-DL.H264-GRP.mkv")
	file(t, yFile, 3000)
	libY := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024).mkv")
	file(t, libY, 3000)
	w.download(t, 2, "Northlight.2024.1080p.WEB-DL.H264-GRP", "imported", 1, yFile, libY)
	// Z: the client's incomplete folder, a torrent still in it.
	inc := filepath.Join(w.cat, "incomplete")
	file(t, filepath.Join(inc, "Kestrel.2024.2160p.BluRay", "Kestrel.2024.2160p.BluRay.mkv.!qB"), 500)
	// SABnzbd unpacking.
	file(t, filepath.Join(w.cat, "_UNPACK_Wren.2025.1080p.WEB-DL", "Wren.2025.1080p.WEB-DL.mkv"), 700)
	// U: one file in a folder the client no longer has, imported: a real leftover.
	uDir := filepath.Join(w.cat, "Glass.Harbour.2025.1080p.BluRay.x264-FLUX")
	uFile := filepath.Join(uDir, "Glass.Harbour.2025.1080p.BluRay.x264-FLUX.mkv")
	file(t, uFile, 2000)
	libU := filepath.Join(w.lib, "Glass Harbour (2025)", "Glass Harbour (2025).mkv")
	file(t, libU, 2000)
	w.download(t, 3, "Glass.Harbour.2025.1080p.BluRay.x264-FLUX", "imported", 1, uFile, libU)
	w.fc.items = []client.Item{
		{ID: "hashX", OutputPath: filepath.ToSlash(x), State: client.Completed},
		{ID: "hashY", OutputPath: filepath.ToSlash(yFile), State: client.Completed},
		{ID: "hashZ", OutputPath: filepath.ToSlash(filepath.Join(inc, "Kestrel.2024.2160p.BluRay")), State: client.Downloading},
	}
	found, err := w.s.FindLeftovers(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]Leftover{}
	for _, l := range found.Items {
		listed[pathKey(filepath.FromSlash(l.Path))] = l
	}
	for _, used := range []string{x, yDir, inc, filepath.Join(w.cat, "_UNPACK_Wren.2025.1080p.WEB-DL")} {
		if l, ok := listed[pathKey(used)]; ok {
			t.Errorf("a folder the client uses is listed: %+v", l)
		}
		if _, err := w.s.RemoveLeftover(ctx, filepath.ToSlash(used)); err == nil {
			t.Errorf("Remove took %s, which the client uses", used)
		}
	}
	if _, err := os.Stat(yFile); err != nil {
		t.Fatalf("the seeding torrent's file went: %v", err)
	}
	// What no client item uses is listed as the download it was: this
	// client can't list the folders it saves into, so the download's own
	// entry is its file, listed once, and the folder holding it is never
	// handed whole to it (with whatever else may be in it).
	u, ok := listed[pathKey(uFile)]
	if !ok || u.Kind != LeftImported || u.DownloadID != 3 || len(found.Items) != 1 {
		t.Fatalf("the real leftover: %+v (listed: %v)", u, found.Items)
	}
	if _, ok := listed[pathKey(uDir)]; ok {
		t.Fatalf("the folder holding the download's file is listed: %v", found.Items)
	}
}

// Item 154: Remove all imported skipped, without a word, every leftover
// changed in the last half hour or dated ahead of this computer's clock,
// and answered "Freed 0 B". Class: every clean-up that waits says what it
// kept, why and until when: each such leftover carries its wait, Remove all
// imported returns what it kept, and one dated more than a day ahead is
// named for System health (LeftoversAhead), or it would wait for good.
func TestRemoveAllImportedSaysWhatWaits(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	now := w.s.Clock.Now()
	mk := func(id int64, title string, at time.Time) string {
		dir := filepath.Join(w.cat, title)
		f := filepath.Join(dir, title+".mkv")
		file(t, f, 1000)
		lib := filepath.Join(w.lib, title, title+".mkv")
		file(t, lib, 1000)
		w.download(t, id, title, "imported", 1, dir, lib)
		touch(t, f, at)
		touch(t, dir, at)
		return dir
	}
	old := mk(1, "Lanternfall.2023.1080p.WEB-DL.H264-GRP", now.Add(-2*time.Hour))
	recent := mk(2, "Northlight.2024.1080p.WEB-DL.H264-GRP", now.Add(-4*time.Minute))
	ahead := mk(3, "Kestrel.2024.1080p.WEB-DL.H264-GRP", now.Add(3*24*time.Hour))

	removed, kept, err := w.s.RemoveImportedLeftovers(ctx, "a person")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || pathKey(filepath.FromSlash(removed[0].Path)) != pathKey(old) {
		t.Fatalf("removed %+v, want only the old one", removed)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatalf("the recent one went: %v", err)
	}
	byPath := map[string]Leftover{}
	for _, l := range kept {
		byPath[pathKey(filepath.FromSlash(l.Path))] = l
	}
	r := byPath[pathKey(recent)]
	if r.Wait != "changed 4 minutes ago; it goes once it has been quiet for 30 minutes" || r.WaitUntil != now.Add(26*time.Minute).UnixMilli() {
		t.Errorf("the recent one: wait %q until %d, want 26 minutes from now", r.Wait, r.WaitUntil)
	}
	a := byPath[pathKey(ahead)]
	if !strings.Contains(a.Wait, "3 days ahead of this computer's clock") || !strings.Contains(a.Wait, "check the clock") {
		t.Errorf("the one dated ahead: %q", a.Wait)
	}
	if got := w.s.LeftoversAhead(); len(got) != 1 || pathKey(filepath.FromSlash(got[0].Path)) != pathKey(ahead) {
		t.Errorf("System health's list of those far ahead: %+v", got)
	}
}
