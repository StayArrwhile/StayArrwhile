package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestAMissingSearchLeavesABusyAlbum: before searching a wanted album, the
// missing search fits its edition to the files it has (item 93), in the
// album's turn (F35 stage 2). While the album's files are being imported
// or moved, that turn is taken, and the search used to go ahead without
// the fit: an indexer query, and a decision on what the busy import hadn't
// recorded yet. Over the class of step 3's CI failure (a reader deciding
// on what a busy writer hasn't recorded): the busy album is left for the
// next search, unsearched and not marked searched; the others are searched.
// Without waiting (item 182.6): a move holds every album of the artist, and
// waiting a search's 30 s for each stalled the search for hours; the
// search's own wait is left as it is here, so a wait shows.
func TestAMissingSearchLeavesABusyAlbum(t *testing.T) {
	w := newMusicWorld(t, nil)
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "all", "search": false, "name": "The Northern Arc"})
	albums := albumsByTitle(w.waitArtistReady(t, ar["id"].(float64), 30*time.Second))
	busy := int64(albums["Glass Weather"]["id"].(float64))

	// The turn is held here and the search runs on its own goroutine, as an
	// import's and a search's do.
	unlock := w.h.app.Items.Lock("album", busy)
	done := make(chan error, 1)
	go func() {
		_, _, err := w.h.app.Acquire.MissingAlbums(context.Background(), 50)
		done <- err
	}()
	var err error
	select {
	case err = <-done:
	case <-time.After(20 * time.Second):
		unlock()
		t.Fatal("the missing search waited on the busy album")
	}
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	searched := func(id int64) bool {
		var at int64
		_ = w.h.app.DB.SQL.QueryRow(`SELECT COALESCE(last_search_at, 0) FROM albums WHERE id = ?`, id).Scan(&at)
		return at > 0
	}
	if searched(busy) {
		t.Error("the album whose files were busy was searched; it waits for the next search")
	}
	var others int
	_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM albums WHERE id != ? AND COALESCE(last_search_at, 0) > 0`, busy).Scan(&others)
	if others == 0 {
		t.Error("no other wanted album was searched")
	}
}

// TestARefreshDoesntWaitForABusyAlbum is item 182.6's class (rule 8):
// every long wait outside a job that owns the title. An artist refresh
// writes each album's track lists in the album's turn (F35 stage 2), and
// waited 30 s for each busy one; a move holds every album of the artist,
// so a refresh during it stalled for 30 s an album. A busy album is left
// for the next refresh, at once.
func TestARefreshDoesntWaitForABusyAlbum(t *testing.T) {
	w := newMusicWorld(t, nil)
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "all", "search": false, "name": "The Northern Arc"})
	id := int64(ar["id"].(float64))
	albums := albumsByTitle(w.waitArtistReady(t, float64(id), 30*time.Second))
	unlock := w.h.app.Items.Lock("album", int64(albums["Glass Weather"]["id"].(float64)))
	done := make(chan error, 1)
	go func() {
		_, err := w.h.app.Music.Refresh(context.Background(), id)
		done <- err
	}()
	select {
	case err := <-done:
		unlock()
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(15 * time.Second):
		unlock()
		<-done
		t.Fatal("the refresh waited for the busy album")
	}
}
