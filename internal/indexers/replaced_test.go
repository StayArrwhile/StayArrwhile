package indexers

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// held serves a fake indexer, but holds its first search until released:
// a search still out when the indexer is replaced.
type held struct {
	next    http.Handler
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (h *held) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("t") != "caps" {
		first := false
		h.once.Do(func() { first = true })
		if first {
			close(h.started)
			<-h.release
		}
	}
	h.next.ServeHTTP(w, r)
}

// Field notes item 109 (v0.4.2): deleting an indexer and adding one by the
// same name gives the new one the old one's id (SQLite reuses the highest
// freed rowid), and a search that was still out on the old one recorded
// its answer under that id, onto the new indexer: here, the old one's
// success cleared the new one's 429 rest. In the e2e suite phase5 replaces
// the imported Breakwater while phase4's series search is still running.
func TestALateAnswerFromAReplacedIndexerLeavesTheNewOneAlone(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := New(d, sec, clk, events.New(clk.Now), log)

	rel := []testfakes.Release{{Title: "Wren.2025.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 6 << 30, Age: 80 * time.Hour, Seeders: 15}}
	oldFake := testfakes.NewIndexer(true, "old-key", rel)
	defer oldFake.Close()
	h := &held{next: oldFake.Handler(), started: make(chan struct{}), release: make(chan struct{})}
	oldSrv := httptest.NewServer(h)
	defer oldSrv.Close()
	newFake := testfakes.NewIndexer(true, "new-key", rel)
	defer newFake.Close()
	newFake.RateLimit(3*time.Hour + 20*time.Minute)

	in := Input{Name: "Breakwater", Kind: "torznab", URL: oldSrv.URL, APIKey: "old-key", Enabled: true, EnableRSS: true, EnableSearch: true}
	old, err := svc.Create(ctx, in)
	if err != nil {
		t.Fatalf("add the first Breakwater: %v", err)
	}

	// A search goes out to it and waits there.
	done := make(chan []Result)
	go func() {
		_, res, _ := svc.Search(ctx, newznab.Query{Type: "search", Q: "Wren"}, Filter{})
		done <- res
	}()
	select {
	case <-h.started:
	case <-time.After(20 * time.Second):
		t.Fatal("the search never reached the first Breakwater")
	}

	// Meanwhile the owner replaces it (phase5's reference scene does).
	if err := svc.Delete(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	in.URL, in.APIKey = newFake.URL, "new-key"
	nu, err := svc.Create(ctx, in)
	if err != nil {
		t.Fatalf("add the second Breakwater: %v", err)
	}
	if nu.ID != old.ID {
		t.Fatalf("the new Breakwater has id %d, the old one had %d: this test needs the id reused", nu.ID, old.ID)
	}
	// The new one asks us to slow down: it rests for its Retry-After.
	if _, _, err := svc.Search(ctx, newznab.Query{Type: "search", Q: "Kestrel"}, Filter{}); err != nil {
		t.Fatal(err)
	}
	st, err := d.Q.GetIndexerStatus(ctx, nu.ID)
	if err != nil {
		t.Fatal(err)
	}
	wantUntil := clk.Now().Add(3*time.Hour + 20*time.Minute).UnixMilli()
	if st.Reason != ReasonRateLimited || st.DisabledUntil < wantUntil-1000 {
		t.Fatalf("the new Breakwater after its 429: reason %q, until %s", st.Reason, time.UnixMilli(st.DisabledUntil).UTC())
	}

	// Now the old one answers, late.
	close(h.release)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the held search never finished")
	}
	after, err := d.Q.GetIndexerStatus(ctx, nu.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.DisabledUntil != st.DisabledUntil || after.Reason != st.Reason || after.FailureCount != st.FailureCount {
		t.Errorf("the replaced Breakwater's late answer changed the new one's rest: until %s → %s, reason %q → %q, failures %d → %d",
			time.UnixMilli(st.DisabledUntil).UTC().Format("15:04"), time.UnixMilli(after.DisabledUntil).UTC().Format("15:04"),
			st.Reason, after.Reason, st.FailureCount, after.FailureCount)
	}
	r, err := d.Q.GetIndexer(ctx, nu.ID)
	if err != nil {
		t.Fatal(err)
	}
	if why, _, _ := svc.availability(ctx, r, "query"); why == "" {
		t.Errorf("the new Breakwater is available again; it should rest until %s", time.UnixMilli(wantUntil).UTC().Format("15:04"))
	}
}
