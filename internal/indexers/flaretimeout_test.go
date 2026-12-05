package indexers

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Field notes item 132, R8-3: a FlareSolverr-routed indexer's search
// budget ran out as "context canceled" in its requests, read as the caller
// going away: no failure was recorded, no rest, and every search waited the
// whole budget for it again. A timeout is now a timeout, routed or not.
func TestAnIndexerThatRunsOutOfTimeIsRecorded(t *testing.T) {
	for _, fs := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "flaresolverr"}[fs], func(t *testing.T) {
			ctx := context.Background()
			d := dbtest.Open(t)
			clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
			sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
			if err != nil {
				t.Fatal(err)
			}
			svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
			svc.FlareSolverr.Config = func(context.Context) flaresolverr.Config {
				return flaresolverr.Config{URL: "http://127.0.0.1:9", Timeout: 60 * time.Second}
			}
			fake := testfakes.NewIndexer(true, "k", nil)
			defer fake.Close()
			stop := make(chan struct{})
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("t") == "caps" {
					fake.Handler().ServeHTTP(w, r)
					return
				}
				select { // a search that never answers
				case <-r.Context().Done():
				case <-stop:
				}
			}))
			defer srv.Close()
			defer close(stop)
			ix, err := svc.Create(ctx, Input{Name: "Slowpoke", Kind: "torznab", URL: srv.URL, APIKey: "k", Enabled: true,
				EnableRSS: true, EnableSearch: true, FlareSolverr: fs, SearchTimeoutS: 2})
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := svc.Search(ctx, newznab.Query{Type: "search", Q: "Wren"}, Filter{}); err != nil {
				t.Fatal(err)
			}
			st, err := d.Q.GetIndexerStatus(ctx, ix.ID)
			if err != nil {
				t.Fatalf("no status row after a timed-out search: %v", err)
			}
			if st.FailureCount != 1 || !strings.Contains(st.LastError, "in time") {
				t.Fatalf("after a timed-out search: failures %d, last error %q", st.FailureCount, st.LastError)
			}
		})
	}
}
