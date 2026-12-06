package app_test

// Putting right a failed or stopped unit while a share comes and goes, and
// a look while a filing is under way: nothing is let go on one find, and a
// live filing is left alone. In temp folders, against the fake
// MusicBrainz.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/fsx"
	"github.com/stayarrwhile/stayarrwhile/internal/inbox"
)

// R1: "missing twice". The share goes away part-way through a filing (the
// first find, counted with the share away). It comes back, a look starts
// (the music folder and the inbox are there), and the share drops again
// before the look reads the files: one find with both folders there.
func TestOneFindWithTheFoldersThereLetsNothingGo(t *testing.T) {
	w := newInboxWorld(t)
	src := w.drop(t, "Glass Weather", glassWeather())
	it := w.look(t, "Glass Weather")
	ctx := context.Background()
	var mount func()
	placed := 0
	w.svc().Disk = inbox.Disk{
		Link: func(string, string) error { return errors.New("links refused on this share") },
		Move: func(from, to string) error {
			if err := fsx.RenameNoReplace(from, to); err != nil {
				return err
			}
			if strings.Contains(from, "_inbox") {
				if placed++; placed == 2 {
					mount = unmount(t, w)
				}
			}
			return nil
		},
	}
	_, err := w.svc().File(ctx, it.ID, inbox.Pick{})
	if mount == nil {
		t.Fatalf("set-up: the share never went away (filing: %v)", err)
	}
	st, _ := unitState(t, w, it.ID)
	j := unitJournal(t, w, it.ID)
	missing := 0
	for _, p := range j.Placed {
		missing += p.Missing
	}
	t.Logf("after the filing, share away: unit %s, journal names %d, missing counts sum %d", st, len(j.Placed), missing)
	mount() // the share is back: the music folder and the inbox are there
	// ... and drops again as the look reads the files (every name "not there").
	w.svc().Disk = inbox.Disk{Lstat: func(p string) (fs.FileInfo, error) {
		return nil, &fs.PathError{Op: "lstat", Path: p, Err: fs.ErrNotExist}
	}}
	if _, err := w.svc().Look(ctx, nil); err != nil {
		t.Fatalf("the look: %v", err)
	}
	w.svc().Disk = inbox.Disk{}
	st, note := unitState(t, w, it.ID)
	j = unitJournal(t, w, it.ID)
	lib := contents(t, filepath.Join(w.music, "The Northern Arc"))
	t.Logf("after one look with the folders there: unit %s %q; journal names %d; library holds %d %v; inbox holds %d of 8; records %d",
		st, note, len(j.Placed), len(lib), fileNames(lib), len(contents(t, src)), len(trackRecords(t, w)))
	if len(lib) > 0 && (st != "failed" || len(j.Placed) < len(lib)) {
		t.Errorf("%d files are at library names, unrecorded, and after ONE find with the folders there the unit is %s and its journal names %d of them",
			len(lib), st, len(j.Placed))
	}
}

// R2: a look that runs while a filing is under way (its files being
// placed) leaves it alone: the unit is "filing" in the database, and the
// look now puts right units left "filing".
func TestALookDuringALiveFilingLeavesItAlone(t *testing.T) {
	for _, mode := range []string{"links", "moves"} {
		t.Run(mode, func(t *testing.T) {
			w := newInboxWorld(t)
			src := w.drop(t, "Glass Weather", glassWeather())
			it := w.look(t, "Glass Weather")
			ctx := context.Background()
			n := 0
			var lookErr error
			during := func() {
				if n++; n == 3 {
					_, lookErr = w.svc().Look(ctx, nil)
				}
			}
			d := inbox.Disk{Link: func(from, to string) error {
				if err := os.Link(from, to); err != nil {
					return err
				}
				during()
				return nil
			}}
			if mode == "moves" {
				d = inbox.Disk{
					Link: func(string, string) error { return errors.New("links refused on this share") },
					Move: func(from, to string) error {
						if err := fsx.RenameNoReplace(from, to); err != nil {
							return err
						}
						if strings.Contains(from, "_inbox") {
							during()
						}
						return nil
					},
				}
			}
			w.svc().Disk = d
			_, err := w.svc().File(ctx, it.ID, inbox.Pick{})
			w.svc().Disk = inbox.Disk{}
			st, note := unitState(t, w, it.ID)
			t.Logf("filing: %v; look: %v; unit %s %q; records %d; inbox holds %d of 8", err, lookErr, st, note, len(trackRecords(t, w)), len(contents(t, src)))
			if n < 3 || err != nil || st != "filed" || len(trackRecords(t, w)) != 8 || len(contents(t, src)) != 0 {
				t.Errorf("a look during the filing disturbed it: %v, unit %s, %d records, %d of 8 left in the inbox", err, st, len(trackRecords(t, w)), len(contents(t, src)))
			}
		})
	}
}
