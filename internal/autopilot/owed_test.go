package autopilot

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
)

// unreachableClient is the fake client, but its Remove fails as a client
// that can't be reached does, with the URL it was asked at, while *down.
type unreachableClient struct {
	*fakeClient
	down *bool
}

func (c *unreachableClient) Remove(ctx context.Context, id string, data bool) error {
	if *c.down {
		return &url.Error{Op: "Post", URL: "http://192.0.2.9:8080/api/v2/torrents/delete",
			Err: &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: errors.New("connection refused")}}}
	}
	return c.fakeClient.Remove(ctx, id, data)
}

func (w *world) unreachable() *bool {
	down := new(bool)
	w.dl.NewClient = func(dbgen.DownloadClient, string) client.Client {
		return &unreachableClient{fakeClient: w.fc, down: down}
	}
	return down
}

// noAddress fails when a text shown to the owner carries the address the
// client was asked at.
func noAddress(t *testing.T, what, text string) {
	t.Helper()
	if strings.Contains(text, "http") || strings.Contains(text, "192.0.2.9") {
		t.Errorf("%s shows the client's address: %q", what, text)
	}
}

// A rescue its client didn't complete stored "Removed with its data" as
// the download's error, its History line and its blocklist reason, and
// its card showed the raw error with the client's URL. What is stored
// doesn't claim the removal now, and the card says why in plain words.
func TestAnIncompleteRescueDoesntSayItWasRemoved(t *testing.T) {
	w := newWorld(t)
	down := w.unreachable()
	*down = true
	start := w.clk.Now()
	id := w.grab(t, "ccc", "Northlight.2024.2160p.WEB-DL-NOSEED", client.Item{Seeders: 0, Progress: 0.1})
	w.pollAt(t, start, time.Minute)
	w.pollAt(t, start, 76*time.Minute) // grace (15 min), then the rule (60 min)
	d := w.download(t, id)
	var hist, block string
	if err := w.db.SQL.QueryRow(`SELECT data_json FROM history WHERE event = 'failed'`).Scan(&hist); err != nil {
		t.Fatal(err)
	}
	if err := w.db.SQL.QueryRow(`SELECT reason FROM blocklist`).Scan(&block); err != nil {
		t.Fatal(err)
	}
	for what, text := range map[string]string{"its error": d.Error, "its History line": hist, "its blocklist reason": block} {
		if strings.Contains(text, "Removed") || !strings.Contains(text, "Rescued as stuck: No seeders") {
			t.Errorf("%s says %q", what, text)
		}
	}
	c := stillThereCard(t, w.cards(t))
	noAddress(t, "the card", c.Detail)
	if !strings.Contains(c.Detail, "qBittorrent didn't remove it: it couldn't be reached") {
		t.Errorf("the card says %q", c.Detail)
	}
	noAddress(t, "the clean-up note", d.CleanupNote)
	for _, e := range w.entries(t) {
		noAddress(t, "the log", e.Reason+" "+e.Detail)
	}
}

// Block and search again by itself (an import held for its audio) went
// through a Remove that only logged a client's failure, and the log said
// "Removed with its data" while the download went on in the client. The
// removal is owed now: the log says it wasn't removed yet, a card says so
// until it lands, and a later poll removes it with its data.
func TestBlockAndSearchAgainTheClientDidntDoSaysSo(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	down := w.unreachable()
	*down = true
	id := w.grab(t, "fff", "Northlight.2024.1080p.WEB-DL.KOR", client.Item{Seeders: 20, Progress: 1, State: client.Completed})
	if _, err := w.db.SQL.Exec(`UPDATE downloads SET status = 'blocked' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	w.ap.searchAgain(ctx, w.download(t, id), &importer.Blocked{Detail: "Its audio is Korean, and its profile wants English. The release named no language."})
	e := w.entries(t)[0]
	if e.Action != ActRescued || e.Outcome != Failed || strings.Contains(e.Reason, "Removed with its data") || !strings.Contains(e.Reason, "not removed") ||
		!strings.Contains(e.Reason, "Its audio is Korean") {
		t.Fatalf("the log says %+v", e)
	}
	noAddress(t, "the log", e.Reason+" "+e.Detail)
	c := stillThereCard(t, w.cards(t))
	if c.Area != AreaImports {
		t.Errorf("card %+v", c)
	}
	noAddress(t, "the card", c.Detail)
	if d := w.download(t, id); !downloads.RemovalOwed(d) || count(t, w.db, `SELECT count(*) FROM blocklist`) != 1 {
		t.Fatalf("status %s, clean-up %q: want it blocklisted and its removal owed", d.Status, d.Cleanup)
	}
	*down = false
	w.pollAt(t, w.clk.Now(), time.Minute)
	if got := w.fc.removed; len(got) != 1 || got[0] != "fff data" {
		t.Fatalf("removed %v, want it removed once, with its data", got)
	}
	if cs := w.cards(t); len(cs) != 0 {
		t.Fatalf("the card stays after the removal: %+v", cs)
	}
}
