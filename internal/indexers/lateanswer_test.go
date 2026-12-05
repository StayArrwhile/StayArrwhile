package indexers

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 112: a search that was already out when another one met
// a 429 still landed afterwards, and its success cleared the rest the
// indexer had asked for. An answer from a call that started before the
// rest began now changes nothing but the call log; the owner's Test still
// clears the rest.
func TestALateAnswerDoesntClearARestThatBeganAfterIt(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	rel := []testfakes.Release{{Title: "Wren.2025.1080p.WEB-DL.DDP5.1.H.264-NTb", Size: 6 << 30, Age: 80 * time.Hour, Seeders: 15}}
	fake := testfakes.NewIndexer(true, "k", rel)
	defer fake.Close()
	started, release := make(chan struct{}), make(chan struct{})
	var searches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") != "caps" {
			switch searches.Add(1) {
			case 1: // the first search waits until released
				close(started)
				<-release
			case 2: // the second is told to slow down
				w.Header().Set("Retry-After", "7200")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
		}
		fake.Handler().ServeHTTP(w, r)
	}))
	defer srv.Close()
	ix, err := svc.Create(ctx, Input{Name: "Breakwater", Kind: "torznab", URL: srv.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		_, _, _ = svc.Search(ctx, newznab.Query{Type: "search", Q: "Wren"}, Filter{})
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(20 * time.Second):
		t.Fatal("the first search never went out")
	}
	clk.Advance(time.Second) // the 429 comes after the first search began
	if _, _, err := svc.Search(ctx, newznab.Query{Type: "search", Q: "Kestrel"}, Filter{}); err != nil {
		t.Fatal(err)
	}
	st, err := d.Q.GetIndexerStatus(ctx, ix.ID)
	if err != nil || st.Reason != ReasonRateLimited || st.DisabledUntil <= clk.Now().UnixMilli() {
		t.Fatalf("after the 429: %+v %v", st, err)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the held search never finished")
	}
	after, _ := d.Q.GetIndexerStatus(ctx, ix.ID)
	if after.DisabledUntil != st.DisabledUntil || after.Reason != st.Reason || after.FailureCount != st.FailureCount {
		t.Fatalf("a late answer cleared the rest: until %d → %d, reason %q → %q", st.DisabledUntil, after.DisabledUntil, st.Reason, after.Reason)
	}
	// The owner's Test still clears it.
	if res, err := svc.Test(ctx, ix.ID); err != nil || !res.OK {
		t.Fatalf("Test: %+v %v", res, err)
	}
	if cleared, _ := d.Q.GetIndexerStatus(ctx, ix.ID); cleared.DisabledUntil != 0 {
		t.Fatalf("the owner's Test should clear the rest: until %d", cleared.DisabledUntil)
	}
}

// Field notes item 119: an album search counted a resting films-only site
// (no audio categories) as an indexer it couldn't ask, so it said "searched
// 1 of 2" and queued the search again for when it was back. Such a site
// isn't one to ask for an album, resting or not.
func TestAnAlbumSearchDoesntWaitForAFilmsOnlySite(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	tunes := testfakes.NewIndexer(true, "k", nil)
	defer tunes.Close()
	films := testfakes.NewIndexer(true, "k", nil)
	defer films.Close()
	films.CapsXML = `<?xml version="1.0" encoding="UTF-8"?><caps><server title="YTS"/><searching><search available="yes" supportedParams="q"/>` +
		`<movie-search available="yes" supportedParams="q,imdbid"/></searching><categories><category id="2000" name="Movies"/></categories></caps>`
	if _, err := svc.Create(ctx, Input{Name: "Tunes", Kind: "torznab", URL: tunes.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true}); err != nil {
		t.Fatal(err)
	}
	yts, err := svc.Create(ctx, Input{Name: "YTS", Kind: "torznab", URL: films.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Q.UpsertIndexerStatus(ctx, dbgen.UpsertIndexerStatusParams{IndexerID: yts.ID, DisabledUntil: clk.Now().Add(time.Hour).UnixMilli(),
		FailureCount: 3, LastError: "didn't answer", UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	_, results, err := svc.SearchAlbum(ctx, AlbumQuery{Artist: "The Northern Arc", Album: "Lowland Static"})
	if err != nil {
		t.Fatal(err)
	}
	if note := CoverageNote(results); note != "" {
		t.Fatalf("an album search waited for a films-only site: %q", note)
	}
}
