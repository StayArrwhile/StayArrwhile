package indexers

import (
	"bytes"
	"context"
	"io"
	"log/slog"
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

// Field notes item 132, R8-7: SQLite gives a new indexer a deleted one's
// id, and the deleted one's 429 pause (kept in memory under "ix:<id>")
// carried over: the new, healthy indexer was "paused until" for hours.
// Deleting an indexer now forgets its pause and pace.
func TestANewIndexerWithAReusedIDStartsClean(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	rel := []testfakes.Release{{Title: "Wren.2025.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 6 << 30, Age: 80 * time.Hour, Seeders: 15}}
	oldFake := testfakes.NewIndexer(true, "k", rel)
	defer oldFake.Close()
	oldFake.FailSearchWith = 429
	oldFake.RetryAfter = func() time.Duration { return 2 * time.Hour }
	old, err := svc.Create(ctx, Input{Name: "Old", Kind: "torznab", URL: oldFake.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	_, _, _ = svc.Search(ctx, newznab.Query{Type: "search", Q: "Wren"}, Filter{})
	if err := svc.Delete(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	newFake := testfakes.NewIndexer(true, "k2", rel)
	defer newFake.Close()
	nu, err := svc.Create(ctx, Input{Name: "New", Kind: "torznab", URL: newFake.URL, APIKey: "k2", Enabled: true, EnableRSS: true, EnableSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	if nu.ID != old.ID {
		t.Fatalf("the test needs the id reused (%d vs %d)", nu.ID, old.ID)
	}
	found, res, err := svc.Search(ctx, newznab.Query{Type: "search", Q: "Wren"}, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) == 0 {
		t.Fatalf("the new indexer (healthy, id %d reused) returned nothing: %+v", nu.ID, res)
	}
}

// Field notes item 132, R8-6: the health check's light test for a
// Newznab/Torznab indexer was t=caps only, which a Prowlarr or Jackett feed
// answers without the tracker behind it, so a tracker that was down came
// back "healthy" whenever its rest ended and never rested longer. The
// health check now asks for a release too.
func TestTheHealthCheckDoesntTakeCapsForHealth(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	fake := testfakes.NewIndexer(true, "k", nil)
	defer fake.Close()
	ix, err := svc.Create(ctx, Input{Name: "Proxy feed", Kind: "torznab", URL: fake.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	fake.FailNextWith(1000, 500) // searches fail; t=caps still answers
	fail3 := func() {
		for i := 0; i < 3; i++ {
			if _, _, err := svc.Search(ctx, newznab.Query{Type: "search", Q: "Wren"}, Filter{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	fail3()
	st, _ := d.Q.GetIndexerStatus(ctx, ix.ID)
	first := time.Duration(st.DisabledUntil-clk.Now().UnixMilli()) * time.Millisecond
	clk.Advance(6 * time.Minute)
	if _, recovered, _ := svc.HealthCheck(ctx); recovered != 0 {
		t.Errorf("the health check called a failing tracker recovered")
	}
	fail3()
	st, _ = d.Q.GetIndexerStatus(ctx, ix.ID)
	second := time.Duration(st.DisabledUntil-clk.Now().UnixMilli()) * time.Millisecond
	if second <= first {
		t.Errorf("the rest didn't grow: %s, then %s, though every search failed", first, second)
	}
}
