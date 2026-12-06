package downloads

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// A clean-up deletes files only after the client has said that nothing it
// has uses them, never on an error (the lessons of item 157 D-2 and D-3).

// northlightWaiting is an imported torrent waiting for Remove after import,
// its folder in the download folder and its own copy in the library.
func northlightWaiting(t *testing.T, w *leftWorld) (folder string) {
	t.Helper()
	if _, err := w.s.DB.SQL.Exec(`UPDATE download_clients SET remove_completed = 1`); err != nil {
		t.Fatal(err)
	}
	nl := filepath.Join(w.cat, "Northlight.2024.1080p.BluRay.x264-SPARKS")
	file(t, filepath.Join(nl, "Northlight.2024.1080p.BluRay.x264-SPARKS.mkv"), 3000)
	lib := filepath.Join(w.lib, "Northlight (2024)", "Northlight (2024) [Bluray-1080p].mkv")
	file(t, lib, 3000)
	w.download(t, 1, "Northlight.2024.1080p.BluRay.x264-SPARKS", "imported", 1, nl, lib)
	if _, err := w.s.DB.SQL.Exec(`UPDATE downloads SET cleanup = 'waiting'`); err != nil {
		t.Fatal(err)
	}
	return nl
}

// D-2: the client dropped the imported torrent (its share limit, torrent
// only) while a cross-seeded torrent, another hash with the same files,
// still seeds from its folder. The folder stays.
func TestACrossSeedKeepsTheFolderAClientDroppedTorrentLeft(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		path string // under the download's folder
	}{
		{"the same folder", ""},
		{"a file inside it", "Northlight.2024.1080p.BluRay.x264-SPARKS.mkv"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newLeftWorld(t)
			nl := northlightWaiting(t, w)
			cfg, _ := w.s.DB.Q.GetDownloadClient(ctx, 1)
			w.fc.items = []client.Item{{ID: "crossseedhashb", Title: "Northlight 2024 (cross-seed)",
				OutputPath: filepath.ToSlash(filepath.Join(nl, tc.path)), Category: "stayarr-films.cross-seed"}}
			d, _ := w.s.DB.Q.GetDownload(ctx, 1)
			w.s.cleanUp(ctx, cfg, d, client.Item{}, false, 0)
			d, _ = w.s.DB.Q.GetDownload(ctx, 1)
			if _, err := os.Stat(nl); err != nil {
				t.Fatalf("the folder a cross-seed still seeds from was deleted: %v; note %q", err, d.CleanupNote)
			}
			if !strings.Contains(d.CleanupNote, "Northlight 2024 (cross-seed)") {
				t.Errorf("the note doesn't say what still uses the folder: %q", d.CleanupNote)
			}
		})
	}
}

// D-2, when seeding ends: the client is asked to remove the torrent
// without its files while another torrent seeds from them.
func TestACrossSeedKeepsTheFilesWhenSeedingEnds(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	nl := northlightWaiting(t, w)
	cfg, _ := w.s.DB.Q.GetDownloadClient(ctx, 1)
	d, _ := w.s.DB.Q.GetDownload(ctx, 1)
	own := client.Item{ID: d.DownloadID, OutputPath: filepath.ToSlash(nl), State: client.Completed, SeedingDone: true, Category: "stayarr-films"}
	w.fc.items = []client.Item{own, {ID: "crossseedhashb", Title: "Northlight 2024 (cross-seed)", OutputPath: filepath.ToSlash(nl), Category: "cross-seed"}}
	w.s.cleanUp(ctx, cfg, d, own, true, 0)
	if len(w.fc.removed) != 1 || w.fc.removed[0] != d.DownloadID {
		t.Fatalf("asked the client to remove %v, want the torrent only", w.fc.removed)
	}
	d, _ = w.s.DB.Q.GetDownload(ctx, 1)
	if d.Cleanup != "removed" || !strings.Contains(d.CleanupNote, "Northlight 2024 (cross-seed)") {
		t.Errorf("cleanup %q, note %q", d.Cleanup, d.CleanupNote)
	}
	if _, err := os.Stat(nl); err != nil {
		t.Fatal(err)
	}
}

// When the client can't say what it has, nothing is deleted and the
// download waits for a later poll.
func TestACleanUpWaitsWhenTheClientCantSayWhatItHas(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	nl := northlightWaiting(t, w)
	fc := &catClient{failAll: true}
	w.s.clients[w.cfg.ID] = fc
	cfg, _ := w.s.DB.Q.GetDownloadClient(ctx, 1)
	d, _ := w.s.DB.Q.GetDownload(ctx, 1)
	w.s.cleanUp(ctx, cfg, d, client.Item{}, false, 0)
	d, _ = w.s.DB.Q.GetDownload(ctx, 1)
	if _, err := os.Stat(nl); err != nil || d.Cleanup != "waiting" {
		t.Fatalf("folder %v, cleanup %q note %q", err, d.Cleanup, d.CleanupNote)
	}
	// Once it answers, and nothing uses the folder, it goes.
	fc.failAll = false
	w.s.cleanUp(ctx, cfg, d, client.Item{}, false, 0)
	d, _ = w.s.DB.Q.GetDownload(ctx, 1)
	if _, err := os.Stat(nl); !errors.Is(err, os.ErrNotExist) || d.Cleanup != "removed" {
		t.Fatalf("folder %v, cleanup %q note %q", err, d.Cleanup, d.CleanupNote)
	}
}

// catClient lists items by category; with failAll, the all-categories
// request fails (a timeout on the biggest list a busy client sends).
type catClient struct {
	items   []client.Item
	failAll bool
}

func (c *catClient) Test(context.Context) (string, error)            { return "fake", nil }
func (c *catClient) Add(context.Context, client.Add) (string, error) { return "", nil }
func (c *catClient) Items(_ context.Context, cat string) ([]client.Item, error) {
	if cat == "" {
		if c.failAll {
			return nil, errors.New("qBittorrent didn't answer in time")
		}
		return c.items, nil
	}
	var out []client.Item
	for _, it := range c.items {
		if it.Category == cat {
			out = append(out, it)
		}
	}
	return out, nil
}
func (c *catClient) Remove(context.Context, string, bool) error    { return nil }
func (c *catClient) SetPaused(context.Context, string, bool) error { return nil }
