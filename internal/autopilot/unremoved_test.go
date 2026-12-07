package autopilot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/acquire"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
)

// A download the autopilot stops (refused at its real size, or rescued as
// stuck) is failed, blocklisted and searched again, then removed from its
// client. When the client doesn't remove it (it is restarting, a dropped
// connection), the removal is owed: it was written down as done ("Removed
// with its data"), no card said otherwise, and nothing tried again, so a
// 44 GB release the owner's profile refuses went on downloading beside the
// new search's grab. Now a card says so until the removal lands, and each
// poll tries it again once the client answers.

// stubbornClient is the fake client, but its Remove fails while *down.
type stubbornClient struct {
	*fakeClient
	down *bool
}

func (c *stubbornClient) Remove(ctx context.Context, id string, data bool) error {
	if *c.down {
		return errors.New("connection refused")
	}
	return c.fakeClient.Remove(ctx, id, data)
}

// stubborn makes the world's client fail removals while the returned flag
// is set.
func (w *world) stubborn() *bool {
	down := new(bool)
	w.dl.NewClient = func(dbgen.DownloadClient, string) client.Client { return &stubbornClient{fakeClient: w.fc, down: down} }
	return down
}

func refusedAtRealSize(_ context.Context, d dbgen.Download, size int64) (acquire.RealSize, bool, error) {
	return acquire.RealSize{
		Misfits: []decision.Misfit{{Code: "cf_score_below_min", Text: "Size: over 10 GB scores -10000"}},
		Release: decision.Decision{Candidate: decision.Candidate{Title: d.Title, Size: size}},
		Was:     8 << 30, Profile: "HD Space Saver",
	}, true, nil
}

// sizeGrab is a download grabbed at 8 GiB that its client says is 44.4 GB.
func (w *world) sizeGrab(t *testing.T, hash string) int64 {
	t.Helper()
	title := "Northlight.2024.1080p.BluRay.x264-BIGLIE"
	id := w.grab(t, hash, title, client.Item{Seeders: 50, Progress: 0.1, SpeedBps: 1 << 20, Size: 44_400_000_000})
	if _, err := w.db.SQL.Exec(`UPDATE downloads SET release_json = ? WHERE id = ?`,
		`{"candidate":{"title":"`+title+`","size":8589934592}}`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (w *world) inClient(hash string) bool {
	w.fc.mu.Lock()
	defer w.fc.mu.Unlock()
	_, there := w.fc.items[hash]
	return there
}

// stillThereCard is the one card about a download its client still has.
func stillThereCard(t *testing.T, cards []Card) Card {
	t.Helper()
	if len(cards) != 1 || !strings.Contains(cards[0].Title, "still in the download client") {
		t.Fatalf("cards = %+v, want one saying the download is still in the client", cards)
	}
	return cards[0]
}

// owedUntilTheClientAnswers polls while the client still fails removals,
// then once it answers: the download goes, and so does the card, with a log
// line saying so.
func (w *world) owedUntilTheClientAnswers(t *testing.T, down *bool, hash string, id int64) {
	t.Helper()
	start := w.clk.Now()
	w.pollAt(t, start, time.Minute)
	stillThereCard(t, w.cards(t))
	if !w.inClient(hash) {
		t.Fatal("removed while the client failed every removal")
	}
	*down = false
	w.pollAt(t, start, 2*time.Minute)
	if w.inClient(hash) {
		t.Fatal("still in the client after a poll with the client answering")
	}
	if got := w.fc.removed; len(got) != 1 || got[0] != hash+" data" {
		t.Errorf("removed %v, want it removed once, with its data", got)
	}
	if cs := w.cards(t); len(cs) != 0 {
		t.Errorf("the card stays after the removal: %+v", cs)
	}
	if d := w.download(t, id); d.Status != "failed" || d.Cleanup != "removed" {
		t.Errorf("download %q, clean-up %q (%q)", d.Status, d.Cleanup, d.CleanupNote)
	}
	if e := w.entries(t)[0]; e.Action != ActResolved || !strings.Contains(e.Reason, "Removed from qBittorrent") {
		t.Errorf("the log's newest line: %+v", e)
	}
	w.pollAt(t, start, 3*time.Minute)
	if got := w.fc.removed; len(got) != 1 {
		t.Errorf("removed again after it was gone: %v", got)
	}
}

func TestARefusedDownloadTheClientDidntRemoveIsRemovedLater(t *testing.T) {
	w := newWorld(t)
	w.ap.StartSizeCheck(context.Background())
	w.ap.RealSize = refusedAtRealSize
	down := w.stubborn()
	*down = true
	start := w.clk.Now()
	w.clk.Set(start.Add(time.Minute))
	id := w.sizeGrab(t, "aaa")
	w.pollAt(t, start, 2*time.Minute)
	d := w.download(t, id)
	if d.Status != "failed" || count(t, w.db, `SELECT count(*) FROM blocklist`) != 1 {
		t.Fatalf("download %q, blocklisted %d", d.Status, count(t, w.db, `SELECT count(*) FROM blocklist`))
	}
	c := stillThereCard(t, w.cards(t))
	if c.Area != AreaSize || !strings.Contains(c.Detail, "qBittorrent didn't remove it: connection refused") {
		t.Errorf("card %+v", c)
	}
	e := w.entries(t)[0]
	if e.Action != ActRefused || e.Outcome != Failed || strings.Contains(e.Reason, "Removed with its data") || !strings.Contains(e.Reason, "not removed") {
		t.Errorf("the log says %+v", e)
	}
	w.owedUntilTheClientAnswers(t, down, "aaa", id)
}

func TestRemoveAndSearchAgainTheClientDidntDoSaysSo(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.ap.StartSizeCheck(ctx)
	w.ap.RealSize = refusedAtRealSize
	w.settings(t, func(s *Settings) { s.Size.Mode = Ask })
	down := w.stubborn()
	start := w.clk.Now()
	w.clk.Set(start.Add(time.Minute))
	id := w.sizeGrab(t, "bbb")
	w.pollAt(t, start, 2*time.Minute)
	cards := w.cards(t)
	if len(cards) != 1 || cards[0].Area != AreaSize {
		t.Fatalf("cards = %+v, want the size card", cards)
	}
	*down = true
	if err := w.ap.Resolve(ctx, cards[0].ID, "remove"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if d := w.download(t, id); d.Status != "failed" {
		t.Fatalf("download %q", d.Status)
	}
	stillThereCard(t, w.cards(t))
	w.owedUntilTheClientAnswers(t, down, "bbb", id)
}

func TestARescueTheClientDidntRemoveIsRemovedLater(t *testing.T) {
	w := newWorld(t)
	down := w.stubborn()
	*down = true
	start := w.clk.Now()
	id := w.grab(t, "ccc", "Northlight.2024.2160p.WEB-DL-NOSEED", client.Item{Seeders: 0, Progress: 0.1})
	w.pollAt(t, start, time.Minute)
	w.pollAt(t, start, 76*time.Minute) // grace (15 min), then the rule (60 min)
	if d := w.download(t, id); d.Status != "failed" {
		t.Fatalf("download %q, not rescued", d.Status)
	}
	c := stillThereCard(t, w.cards(t))
	if c.Area != AreaStalled {
		t.Errorf("card %+v", c)
	}
	w.owedUntilTheClientAnswers(t, down, "ccc", id)
}

func TestTryAgainNowAndLeaveItToMe(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	w.settings(t, func(s *Settings) { s.Stalled.Mode = Ask })
	down := w.stubborn()
	start := w.clk.Now()
	for _, hash := range []string{"ddd", "eee"} {
		w.grab(t, hash, "Northlight.2024.2160p.WEB-DL-"+hash, client.Item{Seeders: 0, Progress: 0.1})
	}
	w.pollAt(t, start, time.Minute)
	w.pollAt(t, start, 76*time.Minute)
	*down = true
	for _, c := range w.cards(t) {
		if err := w.ap.Resolve(ctx, c.ID, "rescue"); err != nil {
			t.Fatal(err)
		}
	}
	cards := w.cards(t)
	if len(cards) != 2 {
		t.Fatalf("cards = %+v, want two about downloads still in the client", cards)
	}
	if err := w.ap.Resolve(ctx, cards[0].ID, "retry"); err == nil {
		t.Error("Try again now, with the client failing, said nothing")
	}
	if len(w.cards(t)) != 2 {
		t.Fatal("a card went though nothing was removed")
	}
	*down = false
	if err := w.ap.Resolve(ctx, cards[0].ID, "retry"); err != nil {
		t.Fatalf("Try again now: %v", err)
	}
	if err := w.ap.Resolve(ctx, cards[1].ID, "leave"); err != nil {
		t.Fatalf("I'll remove it myself: %v", err)
	}
	if cs := w.cards(t); len(cs) != 0 {
		t.Fatalf("cards = %+v", cs)
	}
	w.pollAt(t, start, 80*time.Minute)
	if got := w.fc.removed; len(got) != 1 {
		t.Errorf("removed %v: want only the one tried again, the other left to the owner", got)
	}
}
