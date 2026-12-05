package app_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestARefreshWithAlbumsOnDiskEndsInTime: a music refresh takes in the
// albums already in the artist's folder (item 148, Found on disk's
// recording, each album in its turn) and then writes each album's track
// lists in that album's turn (F35 stage 2). The lock isn't re-entrant, so
// a refresh that took an album's turn around the take-in would wait on
// itself for good, silently. A full refresh of an artist with albums on
// disk ends; one that doesn't fails here with what the order check found
// and every goroutine's stack, rather than hanging.
func TestARefreshWithAlbumsOnDiskEndsInTime(t *testing.T) {
	w := newMusicWorld(t, testfakes.AlbumReleases())
	arc := filepath.Join(w.media, "music", "The Northern Arc")
	spec := func(album string, year int, tr []testfakes.MBTrack) []testfakes.TorrentFile {
		return testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "The Northern Arc", Album: album, Year: year, Tracks: tr})
	}
	writeAlbum(t, filepath.Join(arc, "Glass Weather (2022)"), spec("Glass Weather", 2022, testfakes.GlassWeatherTracks))
	writeAlbum(t, filepath.Join(arc, "Lowland Static (2016)"), spec("Lowland Static", 2016, testfakes.NightswimmerTracks[:3]))
	ar := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "all", "search": false, "name": "The Northern Arc"})
	id := ar["id"].(float64)
	endsWithin(t, "the add's refresh", 60*time.Second, func() bool {
		var n int
		_ = w.h.app.DB.SQL.QueryRow(`SELECT count(*) FROM jobs WHERE kind = 'refresh_artist' AND status IN ('queued', 'running')`).Scan(&n)
		return n == 0
	})

	// Two more refreshes at once, as a job and the owner's Refresh can be.
	var ended, failed atomic.Int32
	for range 2 {
		go func() {
			if _, err := w.h.app.Music.Refresh(context.Background(), int64(id)); err != nil {
				t.Errorf("a refresh: %v", err)
				failed.Add(1)
			}
			ended.Add(1)
		}()
	}
	endsWithin(t, "two refreshes at once", 60*time.Second, func() bool { return ended.Load() == 2 })
	if failed.Load() > 0 {
		return
	}
	albums := albumsByTitle(w.artist(t, id))
	if gw := albums["Glass Weather"]; gw["trackFiles"] != float64(8) {
		t.Errorf("Glass Weather after the refreshes: %v", gw)
	}
}

// endsWithin waits for done. When it doesn't come in d, it ends the test
// binary with what the order check found (itemlock/order.go) and every
// goroutine's stack: a turn waiting on itself never ends, and t.Fatal would
// hang too, in the app's shutdown, which waits for the stuck job.
func endsWithin(t *testing.T, what string, d time.Duration, done func() bool) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if done() {
			return
		}
	}
	buf := make([]byte, 8<<20)
	n := runtime.Stack(buf, true)
	fmt.Fprintf(os.Stderr, "--- FAIL: %s: %s didn't end in %s (a turn waiting on itself?)\nThe order check found:\n%s\nEvery goroutine:\n%s\n",
		t.Name(), what, d, strings.Join(itemlock.CheckOrder()(), "\n"), buf[:n])
	os.Exit(1)
}
