package indexers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 157 D-8: a magnet grab sends nothing to the site, yet was recorded
// as a success, which cleared a failing site's count and error (so it
// never reached its rest) and showed it healthy. Class: every call that
// says nothing of the site (here a magnet; a release gone is
// TestAGrabOfAReleaseThatsGoneDoesntRestTheIndexer): it still counts as a
// grab, and leaves the site's health as it was.
func TestAMagnetGrabSaysNothingOfTheSite(t *testing.T) {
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
	ix, err := svc.Create(ctx, Input{Name: "Magnets", Kind: "torznab", URL: fake.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	r, err := d.Q.GetIndexer(ctx, ix.ID)
	if err != nil {
		t.Fatal(err)
	}
	timeout := errors.New(`Get "https://site.invalid/api": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`)
	svc.record(ctx, r, "search", 30*time.Second, timeout, 0)
	clk.Advance(time.Minute)
	svc.record(ctx, r, "search", 30*time.Second, timeout, 0)
	before, err := d.Q.GetIndexerStatus(ctx, ix.ID)
	if err != nil || before.FailureCount != 2 {
		t.Fatalf("two timeouts: %+v %v", before, err)
	}
	var grabsBefore int
	_ = d.SQL.QueryRow(`SELECT count(*) FROM indexer_calls WHERE indexer_id = ? AND kind = 'grab'`, ix.ID).Scan(&grabsBefore)
	clk.Advance(time.Minute)
	if _, _, _, err := svc.Fetch(ctx, ix.ID, "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Wren"); err != nil {
		t.Fatalf("magnet: %v", err)
	}
	after, _ := d.Q.GetIndexerStatus(ctx, ix.ID)
	if after.FailureCount != before.FailureCount || after.LastError != before.LastError || after.AvgMs != before.AvgMs ||
		after.LastOkAt != before.LastOkAt || after.Reason != before.Reason {
		t.Fatalf("a magnet grab that sent nothing changed the site's health:\nbefore %+v\nafter  %+v", before, after)
	}
	var grabs int
	_ = d.SQL.QueryRow(`SELECT count(*) FROM indexer_calls WHERE indexer_id = ? AND kind = 'grab'`, ix.ID).Scan(&grabs)
	if grabs != grabsBefore+1 {
		t.Errorf("the magnet grab isn't counted: %d grabs, want %d", grabs, grabsBefore+1)
	}
}
