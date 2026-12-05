package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestABusyTitleCostsNoIndexerQueries is item 176 (a class check after
// step 3): an automatic search for a film, a series or an album asked the
// indexers first and took the title's turn only to decide, so on a title
// whose files were being imported or moved it spent its queries, then said
// busy; with the per-title searches now Rerun kinds, it could do so again
// soon after. Respect upstream services: a search now looks at the turn
// first (waiting as the decision would, holding nothing across the
// queries) and leaves a busy title for its next look. Class: every
// automatic search that queries indexers for one title (Auto, AutoSeries,
// AutoAlbum), counted at a fake indexer: none while busy, some once free.
func TestABusyTitleCostsNoIndexerQueries(t *testing.T) {
	t.Parallel()
	short := func(o *app.Options) { o.TurnWait = 100 * time.Millisecond }
	// check holds the title's turn on this goroutine, as an import does,
	// and searches on another, as a job does.
	check := func(t *testing.T, ix *testfakes.Indexer, a *app.App, kind string, id int64, search func() (string, error)) {
		t.Helper()
		unlock := a.Items.Lock(kind, id)
		before := ix.QueryCount()
		type out struct {
			reason string
			err    error
		}
		done := make(chan out, 1)
		go func() {
			r, err := search()
			done <- out{r, err}
		}()
		var o out
		select {
		case o = <-done:
		case <-time.After(20 * time.Second):
			unlock()
			t.Fatalf("the %s search waited on the busy title", kind)
		}
		unlock()
		if o.err != nil {
			t.Fatal(o.err)
		}
		if n := ix.QueryCount() - before; n != 0 || o.reason == "" {
			t.Errorf("a busy %s: %d indexer queries, reason %q; want none, and why", kind, n, o.reason)
		}
		before = ix.QueryCount()
		if _, err := search(); err != nil {
			t.Fatal(err)
		}
		if ix.QueryCount() == before {
			t.Errorf("a free %s asked the indexer nothing", kind)
		}
	}
	t.Run("film", func(t *testing.T) {
		t.Parallel()
		w := newFilmWorld(t, nil, short)
		var film map[string]any
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["Any"], "monitored": true, "search": false}, &film), http.StatusCreated)
		id := int64(film["id"].(float64))
		check(t, w.torznab, w.h.app, "film", id, func() (string, error) {
			r, err := w.h.app.Acquire.Auto(context.Background(), id)
			return r.Reason, err
		})
	})
	t.Run("series", func(t *testing.T) {
		t.Parallel()
		w := newSeriesWorldWith(t, nil, short)
		sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "profileId": w.profiles["Any"]})
		id := int64(sr["id"].(float64))
		check(t, w.torznab, w.h.app, "series", id, func() (string, error) {
			r, err := w.h.app.Acquire.AutoSeries(context.Background(), id, nil)
			return r.Reason, err
		})
	})
	t.Run("album", func(t *testing.T) {
		t.Parallel()
		w := newMusicWorldWith(t, nil, short)
		ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "all", "search": false, "name": "The Northern Arc"})
		albums := albumsByTitle(w.waitArtistReady(t, ar["id"].(float64), 30*time.Second))
		id := int64(albums["Glass Weather"]["id"].(float64))
		check(t, w.torznab, w.h.app, "album", id, func() (string, error) {
			r, err := w.h.app.Acquire.AutoAlbum(context.Background(), id)
			return r.Reason, err
		})
	})
}
