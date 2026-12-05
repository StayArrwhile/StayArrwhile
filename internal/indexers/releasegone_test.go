package indexers

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
)

// v0.4.4, item 157 D-1's neighbour: a grab answered 404 (or 410) is that
// release gone from the site, not the site, so the indexer isn't rested
// and its next release can still be grabbed. Any other failed grab still
// rests it at once.
func TestAGrabOfAReleaseThatsGoneDoesntRestTheIndexer(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	status := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("t") == "caps" {
			_, _ = w.Write([]byte(`<caps><searching><search available="yes"/></searching><categories><category id="2000" name="Movies"/></categories></caps>`))
			return
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	ix, err := svc.Create(ctx, Input{Name: "Lighthouse", Kind: "torznab", URL: srv.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range []int{http.StatusNotFound, http.StatusGone} {
		status = code
		if _, _, _, err := svc.Fetch(ctx, ix.ID, srv.URL+"/download/1"); err == nil {
			t.Fatalf("%d: fetched", code)
		}
		if st, err := d.Q.GetIndexerStatus(ctx, ix.ID); err == nil && (st.DisabledUntil > clk.Now().UnixMilli() || st.FailureCount != 0) {
			t.Fatalf("a release gone (%d) rested the indexer: %+v", code, st)
		}
	}
	status = http.StatusInternalServerError
	if _, _, _, err := svc.Fetch(ctx, ix.ID, srv.URL+"/download/1"); err == nil {
		t.Fatal("fetched through a server error")
	}
	if st, err := d.Q.GetIndexerStatus(ctx, ix.ID); err != nil || st.DisabledUntil <= clk.Now().UnixMilli() {
		t.Fatalf("a failed grab no longer rests the indexer: %+v %v", st, err)
	}
}
