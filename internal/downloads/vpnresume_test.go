package downloads

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// The VPN guard pauses an imported torrent still seeding, and resumes it
// when the VPN is back. While it is paused, qBittorrent reports it stopped
// (stoppedUP), the same as a torrent whose own seeding limit stopped it,
// so "Remove after import" must not read that stop as seeding done. The
// guard's record of the pause used to be its only mark, and the resume
// deletes it: a poll that looked at the client before the resume, and
// decided after it, removed the torrent with its files.

// guardClient is a torrent client that lists one torrent as it is now: a
// pause stops it, and a resume starts it again, unless lag is set (the
// client takes the resume but still reports the torrent stopped for a
// moment). then, when set, runs once after the client has made a list and
// before it sends it: something landing between a poll's look at the
// client and its decision.
type guardClient struct {
	listClient
	lag  bool
	then func()
}

func (c *guardClient) Items(context.Context, string) ([]client.Item, error) {
	items := append([]client.Item(nil), c.items...)
	if f := c.then; f != nil {
		c.then = nil
		f()
	}
	return items, nil
}

func (c *guardClient) SetPaused(_ context.Context, id string, paused bool) error {
	for i := range c.items {
		if strings.EqualFold(c.items[i].ID, id) && (paused || !c.lag) {
			c.items[i].SeedingDone = paused
		}
	}
	return nil
}

// stop is the torrent's own seeding limit stopping it.
func (c *guardClient) stop() { c.items[0].SeedingDone = true }

// guardWorld is an imported torrent, still seeding, waiting for "Remove
// after import", which the VPN guard has paused.
func guardWorld(t *testing.T) (w *leftWorld, fc *guardClient, folder string, resume func()) {
	t.Helper()
	ctx := context.Background()
	w = newLeftWorld(t)
	folder = northlightWaiting(t, w)
	d, err := w.s.DB.Q.GetDownload(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	fc = &guardClient{}
	fc.items = []client.Item{{ID: d.DownloadID, Title: d.Title, OutputPath: filepath.ToSlash(folder), State: client.Completed, Category: w.cfg.Category}}
	w.s.clients[w.cfg.ID] = fc
	if err := w.s.PauseTorrent(ctx, w.cfg, d.DownloadID, d.Title); err != nil {
		t.Fatal(err)
	}
	// The guard's resume, as the autopilot does it: the client first, then
	// its record of the pause.
	ref := TorrentRef{ClientID: w.cfg.ID, Hash: strings.ToLower(d.DownloadID), Title: d.Title}
	resume = func() {
		if err := w.s.ResumeTorrent(ctx, ref); err != nil {
			t.Error(err)
		}
		if err := w.s.DB.Q.DeleteVPNPaused(ctx, dbgen.DeleteVPNPausedParams{ClientID: ref.ClientID, Hash: ref.Hash}); err != nil {
			t.Error(err)
		}
	}
	return w, fc, folder, resume
}

func pollOnce(t *testing.T, s *Service) {
	t.Helper()
	if _, err := s.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// kept fails the test if the torrent was removed, or its files deleted.
func kept(t *testing.T, w *leftWorld, fc *guardClient, folder, when string) {
	t.Helper()
	if len(fc.removed) != 0 {
		t.Fatalf("%s: removed %v while it still seeds", when, fc.removed)
	}
	if _, err := os.Stat(folder); err != nil {
		t.Fatalf("%s: its files are gone: %v", when, err)
	}
	if d, _ := w.s.DB.Q.GetDownload(context.Background(), 1); d.Cleanup != "waiting" {
		t.Fatalf("%s: cleanup %q (%s), want it still waiting", when, d.Cleanup, d.CleanupNote)
	}
}

// removedWithFiles fails the test unless the torrent was removed with its
// files.
func removedWithFiles(t *testing.T, w *leftWorld, fc *guardClient, when string) {
	t.Helper()
	d, _ := w.s.DB.Q.GetDownload(context.Background(), 1)
	if len(fc.removed) != 1 || !strings.HasSuffix(fc.removed[0], "+files") || d.Cleanup != "removed" {
		t.Fatalf("%s: removed %v, cleanup %q (%s); want it removed with its files", when, fc.removed, d.Cleanup, d.CleanupNote)
	}
}

// The poll looks at the client while the guard has the torrent paused;
// the VPN comes back, and the guard resumes it, before the poll decides.
func TestAResumeDuringAPollDoesNotEndSeeding(t *testing.T) {
	w, fc, folder, resume := guardWorld(t)
	pollOnce(t, w.s)
	kept(t, w, fc, folder, "a poll while the guard has it paused")

	fc.then = resume
	pollOnce(t, w.s)
	kept(t, w, fc, folder, "a poll that looked before the resume and decided after it")

	// The next poll sees it seeding again; then its own limit stops it.
	pollOnce(t, w.s)
	kept(t, w, fc, folder, "seeding again")
	fc.stop()
	pollOnce(t, w.s)
	removedWithFiles(t, w, fc, "stopped by its own limit")
}

// The client takes the resume but still reports the torrent stopped when
// the poll the resume wakes asks it: that stop is the guard's too.
func TestAResumeTheClientReportsLateDoesNotEndSeeding(t *testing.T) {
	w, fc, folder, resume := guardWorld(t)
	fc.lag = true
	resume()
	pollOnce(t, w.s)
	kept(t, w, fc, folder, "the client still reports the guard's pause")

	// It shows it seeding; later its own limit stops it.
	fc.items[0].SeedingDone = false
	pollOnce(t, w.s)
	kept(t, w, fc, folder, "seeding again")
	fc.stop()
	pollOnce(t, w.s)
	removedWithFiles(t, w, fc, "stopped by its own limit")
}

// A torrent whose own limit stops it again before any poll sees it
// seeding isn't kept for ever: once it has had time to start, its stop is
// believed.
func TestAResumedTorrentStoppedAgainIsRemovedInTime(t *testing.T) {
	w, fc, folder, resume := guardWorld(t)
	fc.lag = true // never seen seeding
	resume()
	pollOnce(t, w.s)
	kept(t, w, fc, folder, "just resumed")
	w.s.Clock.(*clock.Fake).Advance(resumeSettle)
	pollOnce(t, w.s)
	removedWithFiles(t, w, fc, "stopped once it had time to start")
}

// "Remove after import" right after the import reads the same stop, and
// leaves a torrent the guard has just resumed to the poller.
func TestAfterImportLeavesAJustResumedTorrentToThePoller(t *testing.T) {
	ctx := context.Background()
	w, fc, folder, resume := guardWorld(t)
	fc.lag = true
	resume()
	d, _ := w.s.DB.Q.GetDownload(ctx, 1)
	w.s.AfterImport(ctx, d, true)
	kept(t, w, fc, folder, "removed after import")
}
