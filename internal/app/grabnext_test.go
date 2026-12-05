package app_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// Item 157 D-1: a search grabbed only its best release, and when the grab
// refused that one release (a torrent that already failed here, one its
// indexer didn't hand over, one the client turned down) the search failed,
// every later search refused the same release, and the title waited for a
// person. Class: every automatic search's grab, film, series and album
// (RSS uses the same): it moves on to the next accepted release. Here the
// best release's indexer won't hand it over. The same-torrent rule itself
// is downloads.TestSameFailedTorrentIsNotGrabbedAgain.

func TestAFilmSearchMovesOnPastAReleaseItCantGrab(t *testing.T) {
	t.Parallel()
	a := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	b := "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-FLUX"
	w := newFilmWorld(t, []testfakes.Release{
		{Title: a, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001},
		{Title: b, Size: 6 << 30, Age: 72 * time.Hour, Seeders: 50, TMDbID: 812001},
	}, nil)
	w.torznab.Gone(map[int]bool{0: true})
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, nil), http.StatusCreated)
	waitFor(t, "the next release grabbed", 20*time.Second, func() bool { return slices.Contains(w.qbit.Added(), b) })
	if got := w.qbit.Added(); len(got) != 1 {
		t.Errorf("grabbed %v, want only %s", got, b)
	}
}

func TestASeriesSearchPicksAgainPastAPackItCantGrab(t *testing.T) {
	t.Parallel()
	pack := "Undertow.S01.1080p.BluRay.x264-GRP"
	single := "Undertow.S01E01.Pilot.1080p.WEB-DL.DDP5.1.H.264-NTb"
	w := newSeriesWorld(t, []testfakes.Release{
		{Title: pack, Size: 12 << 30, Age: 200 * time.Hour, Seeders: 50, TVDbID: 401001},
		{Title: single, Size: 2300 << 20, Age: 200 * time.Hour, Seeders: 140, TVDbID: 401001},
	})
	w.torznab.Gone(map[int]bool{0: true})
	w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all", "profileId": w.profiles["Any"]})
	w.runJob(t, "missing_search")
	waitFor(t, "the episode's own release grabbed", 20*time.Second, func() bool { return slices.Contains(w.qbit.Added(), single) })
}

func TestAnAlbumSearchMovesOnPastAReleaseItCantGrab(t *testing.T) {
	t.Parallel()
	files := testfakes.AlbumFiles(testfakes.AlbumSpec{Artist: "Brightwater", Album: "Brightwater", Year: 2026, Tracks: testfakes.BrightwaterTracks})
	a := "Brightwater-Brightwater-WEB-FLAC-2026-GRP"
	b := "Brightwater - Brightwater (2026) [FLAC]"
	w := newMusicWorld(t, []testfakes.Release{
		{Title: a, Size: 300 << 20, Age: 3 * time.Hour, Seeders: 60, Category: 3040, Files: files},
		{Title: b, Size: 290 << 20, Age: 5 * time.Hour, Seeders: 20, Category: 3040, Files: files},
	})
	w.torznab.Gone(map[int]bool{0: true})
	w.addArtist(t, testfakes.ArtistMBID(2), map[string]any{"monitor": "all", "search": true})
	waitFor(t, "the next release grabbed", 30*time.Second, func() bool { return slices.Contains(w.qbit.Added(), b) })
}

// A download that disappeared from the client failed without a word about
// its swarm, so the same release is grabbed again (it was refused for
// good, and with no other release the title waited for a person).
func TestADisappearedDownloadIsGrabbedAgain(t *testing.T) {
	t.Parallel()
	a := "Northlight.2024.1080p.BluRay.x264-SPARKS"
	w := newFilmWorld(t, []testfakes.Release{{Title: a, Size: 8 << 30, Age: 72 * time.Hour, Seeders: 90, TMDbID: 812001}}, nil)
	w.qbit.Stick(a, testfakes.Stuck{State: "downloading", Seeds: 20, Speed: 1 << 20})
	expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": 812001, "profileId": w.profiles["HD-1080p"], "monitored": true, "search": true}, nil), http.StatusCreated)
	ctx := context.Background()
	q := w.h.app.DB.Q
	var first dbgen.Download
	waitFor(t, "the first grab, polled", 20*time.Second, func() bool {
		rows, _ := q.ListActiveDownloads(ctx)
		if len(rows) == 1 && rows[0].Status == "downloading" {
			first = rows[0]
			return true
		}
		return false
	})
	// Removed from qBittorrent (by a person, or a share limit) well after its grab.
	w.qbit.Drop(a)
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, `UPDATE downloads SET grabbed_at = grabbed_at - 600000 WHERE id = ?`, first.ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "grabbed again", 30*time.Second, func() bool {
		rows, _ := q.ListActiveDownloads(ctx)
		return len(rows) == 1 && rows[0].ID != first.ID && rows[0].Title == a
	})
}
