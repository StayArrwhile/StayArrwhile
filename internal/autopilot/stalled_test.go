package autopilot

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads/client"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

// fakeClient is a download client that reports what the test says.
type fakeClient struct {
	mu      sync.Mutex
	items   map[string]client.Item
	removed []string // "<hash> data" when removed with its data
	paused  map[string]bool
}

func (c *fakeClient) Test(context.Context) (string, error)            { return "fake", nil }
func (c *fakeClient) Add(context.Context, client.Add) (string, error) { return "new", nil }
func (c *fakeClient) Items(context.Context, string) ([]client.Item, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []client.Item{}
	for _, it := range c.items {
		if c.paused[it.ID] {
			it.State = client.Paused
		}
		out = append(out, it)
	}
	return out, nil
}

func (c *fakeClient) Remove(_ context.Context, id string, data bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if data {
		id += " data"
	}
	c.removed = append(c.removed, id)
	delete(c.items, strings.TrimSuffix(id, " data"))
	return nil
}

func (c *fakeClient) SetPaused(_ context.Context, id string, paused bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.paused == nil {
		c.paused = map[string]bool{}
	}
	c.paused[id] = paused
	return nil
}

func (c *fakeClient) set(it client.Item) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[it.ID] = it
}

type world struct {
	ap  *Service
	dl  *downloads.Service
	clk *clock.Fake
	fc  *fakeClient
	db  *db.DB
}

// newWorld is a database with one qBittorrent client and the autopilot on
// a fake clock. Nothing outside the temp folder is touched.
func newWorld(t *testing.T) *world {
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
	clk := clock.NewFake(time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC))
	bus := events.New(clk.Now)
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	dl := downloads.New(d, sec, clk, bus, log, nil)
	fc := &fakeClient{items: map[string]client.Item{}}
	dl.NewClient = func(dbgen.DownloadClient, string) client.Client { return fc }
	ap := &Service{DB: d, Settings: settings.New(d, clk), Clock: clk, Bus: bus, Log: log, Downloads: dl,
		ItemTitle: func(context.Context, string, int64) string { return "Northlight (2024)" }}
	dl.AfterPoll = ap.AfterPoll
	dl.Annotate = ap.Annotate
	return &world{ap: ap, dl: dl, clk: clk, fc: fc, db: d}
}

// grab records a download grabbed now, as the client lists it.
func (w *world) grab(t *testing.T, hash, title string, it client.Item) int64 {
	t.Helper()
	res, err := w.db.SQL.Exec(`INSERT INTO downloads (client_id, download_id, protocol, item_kind, item_id, title, status, grabbed_at, updated_at)
		VALUES (1, ?, 'torrent', 'film', 1, ?, 'downloading', ?, ?)`, hash, title, w.clk.Now().UnixMilli(), w.clk.Now().UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	it.ID = hash
	it.Title = title
	if it.State == "" {
		it.State = client.Downloading
	}
	w.fc.set(it)
	return id
}

func (w *world) settings(t *testing.T, f func(*Settings)) {
	t.Helper()
	st := Defaults()
	f(&st)
	if _, err := w.ap.Save(context.Background(), st); err != nil {
		t.Fatal(err)
	}
}

// pollAt moves the clock to after (since the start) and polls once.
func (w *world) pollAt(t *testing.T, start time.Time, after time.Duration) {
	t.Helper()
	w.clk.Set(start.Add(after))
	if _, err := w.dl.Poll(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (w *world) download(t *testing.T, id int64) dbgen.Download {
	t.Helper()
	d, err := w.db.Q.GetDownload(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (w *world) entries(t *testing.T) []Entry {
	t.Helper()
	es, err := w.ap.Entries(context.Background(), "", 100)
	if err != nil {
		t.Fatal(err)
	}
	return es
}

func (w *world) cards(t *testing.T) []Card {
	t.Helper()
	cs, err := w.ap.Cards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

func count(t *testing.T, d *db.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := d.SQL.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// TestNoSeedersIsRescued is F8's main rule: a torrent with no seeders for
// longer than the rule (after its grace) is removed from the client with
// its data, blocklisted, searched again and written to History and the
// autopilot's log with the reason. Before then, Activity says what the
// rules are waiting for.
func TestNoSeedersIsRescued(t *testing.T) {
	w := newWorld(t)
	start := w.clk.Now()
	id := w.grab(t, "aaa", "Northlight.2024.2160p.WEB-DL-NOSEED", client.Item{Seeders: 0, Progress: 0.1, SpeedBps: 0})

	// Grace (15 min) then the rule (60 min): nothing happens before 75 min.
	for _, at := range []time.Duration{time.Minute, 10 * time.Minute, 20 * time.Minute, 74 * time.Minute} {
		w.pollAt(t, start, at)
		if d := w.download(t, id); d.Status != "downloading" {
			t.Fatalf("at %s: status %s, want it still downloading", at, d.Status)
		}
	}
	q, _ := w.dl.Queue(context.Background())
	if len(q) != 1 || !strings.Contains(q[0].Watch, "No seeders for 59 min: rescued") || !strings.Contains(q[0].Watch, "at 1 h") {
		t.Fatalf("watch = %+v", q)
	}

	w.pollAt(t, start, 76*time.Minute)
	d := w.download(t, id)
	if d.Status != "failed" || !strings.Contains(d.Error, "No seeders for 1 h 1 min (your rule: 1 h)") {
		t.Fatalf("after the rule: status %s, error %q", d.Status, d.Error)
	}
	if len(w.fc.removed) != 1 || w.fc.removed[0] != "aaa data" {
		t.Fatalf("client removes = %v, want aaa with its data", w.fc.removed)
	}
	if n := count(t, w.db, "SELECT COUNT(*) FROM blocklist WHERE source_title = ?", d.Title); n != 1 {
		t.Fatalf("blocklist rows = %d", n)
	}
	if n := count(t, w.db, "SELECT COUNT(*) FROM history WHERE event = 'failed' AND data_json LIKE '%\"rescue\":true%'"); n != 1 {
		t.Fatalf("rescue history rows = %d", n)
	}
	es := w.entries(t)
	if len(es) != 1 || es[0].Action != ActRescued || es[0].Title != "Northlight (2024)" || !strings.Contains(es[0].Detail, "try 1 of 3") {
		t.Fatalf("log = %+v", es)
	}
	// Once only: the next poll finds nothing to rescue.
	w.pollAt(t, start, 80*time.Minute)
	if len(w.fc.removed) != 1 || len(w.entries(t)) != 1 {
		t.Fatal("rescued twice")
	}
}

// TestRulesThatWait: a download that picks up again starts over; the
// metadata and speed-floor rules have their own clocks; private torrents,
// client faults, a paused torrent and Off are left alone.
func TestRulesThatWait(t *testing.T) {
	cases := []struct {
		name string
		it   client.Item
		set  func(*Settings)
		priv bool
		// rescuedBy is when it should be rescued (0: never within 6 h).
		rescuedBy time.Duration
	}{
		{name: "metadata", it: client.Item{State: client.Queued, Metadata: true}, rescuedBy: 46 * time.Minute},
		{name: "slow", it: client.Item{Seeders: 4, Progress: 0.2, SpeedBps: 5 * 1024}, rescuedBy: 136 * time.Minute},
		{name: "fast enough", it: client.Item{Seeders: 4, Progress: 0.2, SpeedBps: 500 * 1024}},
		{name: "private torrent (client says)", it: client.Item{Seeders: 0, Private: true}},
		{name: "private torrent (at grab)", it: client.Item{Seeders: 0}, priv: true},
		{name: "private allowed", it: client.Item{Seeders: 0}, priv: true, set: func(s *Settings) { s.Stalled.SkipPrivate = false }, rescuedBy: 76 * time.Minute},
		{name: "client fault", it: client.Item{State: client.Warning, Fault: true, Seeders: 0}},
		{name: "paused", it: client.Item{State: client.Paused, Seeders: 0}},
		{name: "queued in the client", it: client.Item{State: client.Queued, Seeders: 0}},
		{name: "off", it: client.Item{Seeders: 0}, set: func(s *Settings) { s.Stalled.Mode = Off }},
		{name: "no-seeders rule off", it: client.Item{Seeders: 0, SpeedBps: 500 * 1024}, set: func(s *Settings) { s.Stalled.NoSeedersMin = 0 }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			if c.set != nil {
				w.settings(t, c.set)
			}
			start := w.clk.Now()
			id := w.grab(t, "bbb", "Northlight.2024.1080p.WEB-DL-SLOW", c.it)
			if c.priv {
				_ = w.db.Q.SetDownloadPrivate(context.Background(), dbgen.SetDownloadPrivateParams{ID: id, Private: 1})
			}
			var rescuedAt time.Duration
			for at := time.Duration(0); at <= 6*time.Hour; at += 5 * time.Minute {
				w.pollAt(t, start, at)
				if w.download(t, id).Status == "failed" {
					rescuedAt = at
					break
				}
			}
			switch {
			case c.rescuedBy == 0 && rescuedAt != 0:
				t.Fatalf("rescued at %s, want it left alone", rescuedAt)
			case c.rescuedBy != 0 && (rescuedAt == 0 || rescuedAt > c.rescuedBy || rescuedAt < c.rescuedBy-10*time.Minute):
				t.Fatalf("rescued at %s, want about %s", rescuedAt, c.rescuedBy)
			}
		})
	}
}

// TestPickingUpStartsOver: a torrent that finds a seeder before the rule
// runs out starts over the next time it loses them.
func TestPickingUpStartsOver(t *testing.T) {
	w := newWorld(t)
	start := w.clk.Now()
	id := w.grab(t, "ccc", "Northlight.2024.2160p-FLAKY", client.Item{Seeders: 0})
	w.pollAt(t, start, 20*time.Minute)
	w.pollAt(t, start, 70*time.Minute) // 55 min without seeders
	w.fc.set(client.Item{ID: "ccc", State: client.Downloading, Seeders: 3, SpeedBps: 900 * 1024})
	w.pollAt(t, start, 72*time.Minute)
	if d := w.download(t, id); d.StallKind != "" || d.StallSince != 0 {
		t.Fatalf("stall kept after it picked up: %+v", d)
	}
	w.fc.set(client.Item{ID: "ccc", State: client.Downloading, Seeders: 0})
	w.pollAt(t, start, 75*time.Minute)
	w.pollAt(t, start, 130*time.Minute) // 55 min again
	if d := w.download(t, id); d.Status != "downloading" {
		t.Fatalf("rescued after %s, the clock didn't start over", w.clk.Now().Sub(start))
	}
	w.pollAt(t, start, 136*time.Minute)
	if d := w.download(t, id); d.Status != "failed" {
		t.Fatalf("status %s at 136 min, want rescued", d.Status)
	}
}

// TestAskMe: in Ask me, the rule raises a Needs you card instead; Keep
// waiting leaves the download alone for good, Rescue now does it.
func TestAskMe(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.settings(t, func(s *Settings) { s.Stalled.Mode = Ask })
	start := w.clk.Now()
	keep := w.grab(t, "ddd", "Northlight.2024.2160p-KEEP", client.Item{Seeders: 0})
	go1 := w.grab(t, "eee", "Northlight.2024.2160p-GO", client.Item{Seeders: 0})
	w.pollAt(t, start, 20*time.Minute)
	w.pollAt(t, start, 80*time.Minute)
	cs := w.cards(t)
	if len(cs) != 2 || cs[0].Title != "Northlight (2024) is stuck" || len(cs[0].Choices) != 2 || cs[0].Choices[0].Action != "rescue" {
		t.Fatalf("cards = %+v", cs)
	}
	if len(w.fc.removed) != 0 {
		t.Fatal("Ask me removed a download by itself")
	}
	q, _ := w.dl.Queue(ctx)
	for _, it := range q {
		if !strings.Contains(it.Watch, "waiting for your decision") {
			t.Fatalf("watch = %q", it.Watch)
		}
	}
	byDL := map[int64]Card{}
	for _, c := range cs {
		byDL[*c.DownloadID] = c
	}
	if err := w.ap.Resolve(ctx, byDL[keep].ID, "keep"); err != nil {
		t.Fatal(err)
	}
	if err := w.ap.Resolve(ctx, byDL[go1].ID, "rescue"); err != nil {
		t.Fatal(err)
	}
	if err := w.ap.Resolve(ctx, byDL[go1].ID, "rescue"); err != ErrNoCard {
		t.Fatalf("a second click = %v, want ErrNoCard", err)
	}
	if d := w.download(t, go1); d.Status != "failed" || !strings.Contains(d.Error, "Rescued by you from Needs you") {
		t.Fatalf("rescued by hand: %s %q", d.Status, d.Error)
	}
	w.pollAt(t, start, 10*time.Hour)
	if d := w.download(t, keep); d.Status != "downloading" || d.Rescue != rescueKept {
		t.Fatalf("kept download: %s rescue %q", d.Status, d.Rescue)
	}
	if len(w.cards(t)) != 0 {
		t.Fatalf("cards left: %+v", w.cards(t))
	}
	acts := []string{}
	for _, e := range w.entries(t) {
		acts = append(acts, e.Action)
	}
	if got := strings.Join(acts, ","); got != "rescued,kept,asked,asked" {
		t.Fatalf("log = %s", got)
	}
}

// TestGivesUpAfterMaxTries: the fourth stalled release of the same film
// isn't rescued; a card says what was tried and offers a search by hand.
// When that download picks up, the card goes by itself.
func TestGivesUpAfterMaxTries(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	for i := 1; i <= 3; i++ {
		start := w.clk.Now()
		id := w.grab(t, strings.Repeat(string(rune('0'+i)), 3), "Northlight.2024.2160p-TRY"+string(rune('0'+i)), client.Item{Seeders: 0})
		w.pollAt(t, start, 20*time.Minute)
		w.pollAt(t, start, 80*time.Minute)
		if w.download(t, id).Status != "failed" {
			t.Fatalf("try %d wasn't rescued", i)
		}
	}
	start := w.clk.Now()
	last := w.grab(t, "fff", "Northlight.2024.2160p-TRY4", client.Item{Seeders: 0})
	w.pollAt(t, start, 20*time.Minute)
	w.pollAt(t, start, 80*time.Minute)
	if d := w.download(t, last); d.Status != "downloading" || d.Rescue != rescueGaveUp {
		t.Fatalf("fourth: %s rescue %q, want it left for the owner", d.Status, d.Rescue)
	}
	cs := w.cards(t)
	if len(cs) != 1 || cs[0].Title != "Northlight (2024) keeps getting stuck" || len(cs[0].Tried) != 3 ||
		!strings.HasPrefix(cs[0].Tried[0], "Northlight.2024.2160p-TRY1: No seeders") || cs[0].Choices[0].Action != "search" {
		t.Fatalf("card = %+v", cs)
	}
	w.fc.set(client.Item{ID: "fff", State: client.Downloading, Seeders: 2, SpeedBps: 800 * 1024})
	w.pollAt(t, start, 85*time.Minute)
	if len(w.cards(t)) != 0 {
		t.Fatal("the card stayed after the download picked up")
	}
	if es := w.entries(t); es[0].Action != ActRecovered {
		t.Fatalf("log = %+v", es[0])
	}
	_ = ctx
}

func TestSettingsValidate(t *testing.T) {
	ok := Defaults()
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		field string
		f     func(*Settings)
	}{
		{"stalled.mode", func(s *Settings) { s.Stalled.Mode = "sometimes" }},
		{"stalled.noSeedersMin", func(s *Settings) { s.Stalled.NoSeedersMin = 2 }},
		{"stalled.maxTries", func(s *Settings) { s.Stalled.MaxTries = 0 }},
		{"vpn.mode", func(s *Settings) { s.VPN.Mode = "auto-ish" }},
		{"vpn.homeIp", func(s *Settings) { s.VPN.IPCheckURL = "https://ip.example.test" }},
		{"vpn.interface", func(s *Settings) { s.VPN.Mode, s.VPN.ClientInterface = Auto, false }},
	} {
		st := Defaults()
		c.f(&st)
		err := st.Validate()
		if ve, ok := err.(*ValidationError); !ok || ve.Field != c.field {
			t.Errorf("%s: %v", c.field, err)
		}
	}
}

// client0 is a torrent the client lists as downloading happily.
func client0() client.Item {
	return client.Item{State: client.Downloading, Seeders: 9, SpeedBps: 4 << 20, Progress: 0.5}
}

// TestStalledCardGoesWithItsDownload: a card that asked about a download
// closes once the download leaves the queue another way (a person removed
// it by hand).
func TestStalledCardGoesWithItsDownload(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t)
	w.settings(t, func(s *Settings) { s.Stalled.Mode = Ask })
	start := w.clk.Now()
	id := w.grab(t, "ggg", "Northlight.2024.2160p-GONE", client.Item{Seeders: 0})
	other := w.grab(t, "hhh", "Northlight.2024.1080p-STILL", client.Item{Seeders: 9, SpeedBps: 4 << 20})
	w.pollAt(t, start, 20*time.Minute)
	w.pollAt(t, start, 80*time.Minute)
	if len(w.cards(t)) != 1 {
		t.Fatalf("cards = %+v", w.cards(t))
	}
	if err := w.dl.Remove(ctx, id, true, false, false); err != nil {
		t.Fatal(err)
	}
	w.pollAt(t, start, 81*time.Minute) // the other download keeps the poll going
	if cs := w.cards(t); len(cs) != 0 {
		t.Fatalf("the card stayed after its download was removed: %+v", cs)
	}
	_ = other
}
