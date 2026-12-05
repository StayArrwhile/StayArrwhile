package found

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/library"
)

func turnsService(t *testing.T) *Service {
	t.Helper()
	return &Service{DB: dbtest.Open(t), Clock: clock.NewFake(time.Date(2026, 12, 4, 1, 0, 0, 0, time.UTC)),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Items: &itemlock.Locks{}, TurnWait: 100 * time.Millisecond}
}

// within runs f and fails the test if it doesn't end in d: a turn waited
// for without bound hangs for a whole move.
func within[T any](t *testing.T, what string, d time.Duration, f func() T) T {
	t.Helper()
	got := make(chan T, 1)
	go func() { got <- f() }()
	select {
	case v := <-got:
		return v
	case <-time.After(d):
		t.Fatalf("%s waited for a busy title's turn without end", what)
		var zero T
		return zero
	}
}

// TestTheRefreshTakeInLeavesABusyAlbum is item 182.4: an artist refresh
// took in its folder (item 148) with each album's turn waited for without
// bound, from a listing made before. During a move, which holds every
// album's turn, it waited the whole move, then recorded the old paths;
// after an MP3 to FLAC import, it recorded the recycled MP3s, so those
// tracks were no longer wanted. Now a busy album is left for the next
// refresh at once, and a file listed but gone by the time the turn comes
// isn't recorded.
func TestTheRefreshTakeInLeavesABusyAlbum(t *testing.T) {
	ctx := context.Background()
	s := turnsService(t)
	dir := t.TempDir()
	here := filepath.Join(dir, "01 - Breakwater.flac")
	if err := os.WriteFile(here, []byte("fLaC"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "02 - Fog Signal.mp3") // recycled by an import after the listing
	files := []audioFile{{here, 4}, {gone, 4}}

	unlock := s.Items.Lock("album", 7)
	n, ok := within(t, "the take-in", 2*time.Second, func() pair { n, ok := s.recordAlbumFiles(ctx, 7, files, 0); return pair{n, ok} }).split()
	unlock()
	if ok || n != 0 {
		t.Fatalf("with the album busy: recorded %d (took the turn: %v)", n, ok)
	}

	n, ok = s.recordAlbumFiles(ctx, 7, files, 0)
	if !ok || n != 1 {
		t.Fatalf("with the album free: recorded %d (took the turn: %v), want only the file still there", n, ok)
	}
	if _, err := s.DB.Q.GetMediaFileByPath(ctx, slash(gone)); err == nil {
		t.Fatal("a file gone since the listing was recorded")
	}
}

type pair struct {
	n  int
	ok bool
}

func (p pair) split() (int, bool) { return p.n, p.ok }

// TestAnAddFromDiskDoesntHangOnABusyTitle is item 182.5: Found on disk's
// Add linked a film's or a series' files in its turn, waited for without
// bound and deaf to the request's end, so an Add hung for a whole move.
// Now it waits a short while, then says the title is being moved.
func TestAnAddFromDiskDoesntHangOnABusyTitle(t *testing.T) {
	ctx := context.Background()
	s := turnsService(t)
	video := filepath.Join(t.TempDir(), "Northlight (2024).mkv")
	if err := os.WriteFile(video, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	busyAnswer := func(err error) bool {
		var p *library.Problem
		return errors.As(err, &p) && p.Status == 409
	}

	unlock := s.Items.Lock("film", 3)
	err := within(t, "the film's link", 2*time.Second, func() error { return s.linkFilm(ctx, 3, slash(video)) })
	unlock()
	if !busyAnswer(err) {
		t.Fatalf("a film being moved: %v, want a 409", err)
	}

	unlock = s.Items.Lock("series", 4)
	err = within(t, "the series' links", 2*time.Second, func() error {
		_, _, err := s.linkEpisodes(ctx, dbSeries(4, t.TempDir()))
		return err
	})
	unlock()
	if !busyAnswer(err) {
		t.Fatalf("a series being moved: %v, want a 409", err)
	}

	// The request's end ends the wait too.
	s.TurnWait = time.Hour
	unlock = s.Items.Lock("film", 3)
	cctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	err = within(t, "the film's link, its request ended", 2*time.Second, func() error { return s.linkFilm(cctx, 3, slash(video)) })
	cancel()
	unlock()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("an ended request: %v", err)
	}

	// Free, it links.
	if err := s.linkFilm(ctx, 3, slash(video)); err != nil {
		t.Fatal(err)
	}
}

func dbSeries(id int64, dir string) dbgen.Series {
	return dbgen.Series{ID: id, Title: "Undertow", Path: slash(dir)}
}
