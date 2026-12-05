package downloads

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// D-3: an imported torrent still seeding, moved to another category, is
// found only by the all-categories lookup. When that one request fails, it
// is "unknown this poll", never "dropped": its folder stays, and a download
// still on its way in that category isn't failed as disappeared.
func TestAFailedLookupIsUnknownNotGone(t *testing.T) {
	ctx := context.Background()
	w := newLeftWorld(t)
	nl := northlightWaiting(t, w)
	fc := &catClient{failAll: true}
	w.s.clients[w.cfg.ID] = fc
	cfg, _ := w.s.DB.Q.GetDownloadClient(ctx, 1)
	if cfg.Category == "" {
		t.Fatal("the client needs a category of its own for this test")
	}
	kite := filepath.Join(w.cat, "Kite.Season.2026.1080p.WEB-DL-GRP")
	w.download(t, 2, "Kite.Season.2026.1080p.WEB-DL-GRP", "downloading", 0.4, kite, "")
	d, _ := w.s.DB.Q.GetDownload(ctx, 1)
	k, _ := w.s.DB.Q.GetDownload(ctx, 2)
	// Both in a category other than the one Settings names now.
	fc.items = []client.Item{
		{ID: d.DownloadID, Category: "films-old", OutputPath: filepath.ToSlash(nl), State: client.Completed},
		{ID: k.DownloadID, Category: "films-old", OutputPath: filepath.ToSlash(kite), State: client.Downloading, Progress: 0.5},
	}
	if _, err := w.s.Poll(ctx); err != nil {
		t.Fatal(err)
	}
	d, _ = w.s.DB.Q.GetDownload(ctx, 1)
	if _, err := os.Stat(nl); err != nil || d.Cleanup != "waiting" {
		t.Fatalf("after one failed lookup: folder %v, cleanup %q note %q", err, d.Cleanup, d.CleanupNote)
	}
	if k, _ = w.s.DB.Q.GetDownload(ctx, 2); k.Status != "downloading" {
		t.Fatalf("a download on its way was taken for gone: %s (%s)", k.Status, k.Error)
	}
}
