package downloads

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

// statusNow is the test world's clock when it starts.
var statusNow = time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)

// statusWorld is a migrated database with one client and one download in
// status, and a Service over it with no jobs queue.
func statusWorld(t *testing.T, status string) (*Service, dbgen.DownloadClient, dbgen.Download) {
	t.Helper()
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "stayarrwhile.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := d.Migrate(ctx, log); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SQL.ExecContext(ctx, `INSERT INTO download_clients (id, kind, name, host, port, created_at) VALUES (1, 'qbittorrent', 'qBittorrent', '127.0.0.1', 8080, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.SQL.ExecContext(ctx, `INSERT INTO downloads (id, client_id, download_id, protocol, item_kind, item_id, title, status, grabbed_at, updated_at)
		VALUES (1, 1, 'abc', 'torrent', 'film', 1, 'Northlight.2024.1080p', ?, 1, 1)`, status); err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(statusNow)
	s := New(d, nil, clk, events.New(clk.Now), log, nil)
	cfg, err := d.Q.GetDownloadClient(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	row, err := d.Q.GetDownload(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s, cfg, row
}

func statusOf(t *testing.T, s *Service) string {
	t.Helper()
	d, err := s.DB.Q.GetDownload(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	return d.Status
}

// TestPollDoesNotOverwriteANewerStatus is field notes item 28: a poll reads
// the queue, asks the client, then writes each download's status. When the
// importer marks a download blocked (or claims it, importing) between that
// read and that write, the poll used to write downloading or completed back
// over it: a Needs-you block silently undone, or an import queued twice.
// The poll's write now applies only if the status is still the one it read.
func TestPollDoesNotOverwriteANewerStatus(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name, read, meanwhile string
		item                  client.Item
	}{
		{"blocked while the poll ran (read as completed)", "completed", "blocked", client.Item{ID: "abc", State: client.Completed, Progress: 1}},
		{"claimed for import while the poll ran", "downloading", "importing", client.Item{ID: "abc", State: client.Completed, Progress: 1}},
		{"blocked while still downloading", "downloading", "blocked", client.Item{ID: "abc", State: client.Downloading, Progress: 0.5}},
		{"removed while the poll ran", "downloading", "removed", client.Item{ID: "abc", State: client.Failed, Message: "error"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, cfg, read := statusWorld(t, c.read)
			// The poll has read the row; now the importer (or a person) writes.
			if err := s.DB.Q.SetDownloadStatus(ctx, dbgen.SetDownloadStatusParams{ID: 1, Status: c.meanwhile, Now: 2}); err != nil {
				t.Fatal(err)
			}
			s.track(ctx, cfg, read, c.item, true)
			if got := statusOf(t, s); got != c.meanwhile {
				t.Errorf("status = %s, want %s kept", got, c.meanwhile)
			}
		})
	}
	// Nothing in between: the poll's write applies as before.
	s, cfg, read := statusWorld(t, "downloading")
	if !s.track(ctx, cfg, read, client.Item{ID: "abc", State: client.Completed, Progress: 1}, true) || statusOf(t, s) != "completed" {
		t.Errorf("an ordinary poll didn't record the finished download: %s", statusOf(t, s))
	}
}

// TestClaimImportOnce: claiming a download for import is a compare-and-set,
// so two import jobs (or an import and a Remove) can't both win.
func TestClaimImportOnce(t *testing.T) {
	ctx := context.Background()
	s, _, read := statusWorld(t, "completed")
	ok, err := s.ClaimImport(ctx, read)
	if err != nil || !ok || statusOf(t, s) != "importing" {
		t.Fatalf("first claim: %v %v, status %s", ok, err, statusOf(t, s))
	}
	if ok, err := s.ClaimImport(ctx, read); err != nil || ok {
		t.Errorf("second claim from the same read won: %v %v", ok, err)
	}
	s2, _, read2 := statusWorld(t, "completed")
	_ = s2.DB.Q.SetDownloadStatus(ctx, dbgen.SetDownloadStatusParams{ID: 1, Status: "removed", Now: 2})
	if ok, _ := s2.ClaimImport(ctx, read2); ok || statusOf(t, s2) != "removed" {
		t.Errorf("claimed a removed download: status %s", statusOf(t, s2))
	}
}
