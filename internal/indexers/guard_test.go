package indexers

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/fetchguard"
	"github.com/stayarrwhile/stayarrwhile/internal/logging"
	"github.com/stayarrwhile/stayarrwhile/internal/secrets"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

const aTorrent = "d8:announce35:http://tracker.example/announce4:infod4:name4:Wreneee"

// The class (rule 8): a link an indexer hands out, and every redirect from
// it, reaches this machine or the local network only at the indexer's own
// address, for every kind of indexer. A link that answers with nothing is
// refused too, so the grab never hands the link to the download client to
// fetch itself. Here "the local network" is another server on 127.0.0.1,
// beside the indexer's own.
func TestAnIndexersLinksReachTheLocalNetworkOnlyAtItsOwnAddress(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	clk := clock.NewFake(time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC))
	sec, err := secrets.New(d, bytes.Repeat([]byte{7}, 32), logging.NewRedactor(), clk)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(d, sec, clk, events.New(clk.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	svc.DefinitionsDir = t.TempDir()
	def, err := os.ReadFile("../../testdata/cardigann/definitions/lantern.yml")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.DefinitionsDir, "lantern.yml"), def, 0o600); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile("../../testdata/cardigann/fixtures/lantern/search.html")
	if err != nil {
		t.Fatal(err)
	}
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, aTorrent) }))
	defer other.Close()
	// Each indexer serves a release at /dl/1.torrent, nothing at
	// /dl/empty.torrent, and sends /away on to the other server.
	serve := func(rest http.Handler) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/dl/1.torrent":
				_, _ = io.WriteString(w, aTorrent)
			case "/dl/empty.torrent":
				w.Header().Set("Content-Type", "application/x-bittorrent")
			case "/away":
				http.Redirect(w, r, other.URL+"/dl/1.torrent", http.StatusFound)
			default:
				rest.ServeHTTP(w, r)
			}
		}))
	}
	fake := testfakes.NewIndexer(true, "k", nil)
	defer fake.Close()
	torznab := serve(fake.Handler())
	defer torznab.Close()
	lantern := serve(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(page)
	}))
	defer lantern.Close()

	for _, in := range []Input{
		{Name: "Harbour Torznab", Kind: "torznab", URL: torznab.URL, APIKey: "k", Enabled: true, EnableRSS: true, EnableSearch: true},
		{Name: "Lantern", Kind: "cardigann", DefinitionID: "lantern", URL: lantern.URL, Enabled: true, EnableRSS: true, EnableSearch: true},
	} {
		ix, err := svc.Create(ctx, in)
		if err != nil {
			t.Fatalf("%s: %v", in.Name, err)
		}
		if data, _, _, err := svc.Fetch(ctx, ix.ID, in.URL+"/dl/1.torrent"); err != nil || string(data) != aTorrent {
			t.Errorf("%s: its own link: %q %v", in.Name, data, err)
		}
		clk.Advance(time.Hour)
		if data, _, magnet, err := svc.Fetch(ctx, ix.ID, in.URL+"/dl/empty.torrent"); err == nil || !strings.Contains(err.Error(), "nothing") {
			t.Errorf("%s: a link that answers with nothing: %q %q %v, want it refused", in.Name, data, magnet, err)
		}
		for _, link := range []string{other.URL + "/dl/1.torrent", in.URL + "/away"} {
			clk.Advance(time.Hour) // past the rest the refused grab before it brought
			if data, _, _, err := svc.Fetch(ctx, ix.ID, link); !errors.Is(err, fetchguard.ErrLocal) {
				t.Errorf("%s: %s: %q %v, want it refused", in.Name, link, data, err)
			}
		}
	}
}
