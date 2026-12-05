package acquire

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
)

// TestDiskScanLeavesATitleBeingMoved is F35 stage 2 item 6 ("disk scans
// take the same turn"), over the class of v0.4.4 step 3's CI failure: a
// reader deciding on what a busy writer hasn't recorded yet. A move on one
// disk renames the title's folder and then records its new path; between
// the two the old path is gone and the library still names it. The scan's
// transaction re-checks against an import (R2-6), not a move, so it forgot
// the file there, and the title read as missing and was grabbed again.
// While a title's turn is taken, the scan now leaves its files for the
// next scan; once it is free, a file really gone is forgotten.
func TestDiskScanLeavesATitleBeingMoved(t *testing.T) {
	ctx := context.Background()
	d := dbtest.Open(t)
	items := &itemlock.Locks{}
	j := &Jobs{S: &Service{DB: d, Items: items, Clock: clock.NewFake(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	folder := filepath.ToSlash(filepath.Join(t.TempDir(), "Northlight (2024)")) // renamed away: not on disk
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := d.SQL.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO quality_profiles (id, name, cutoff, items_json, created_at, updated_at) VALUES (1, 'Any', 1, '[]', 1, 1)`)
	exec(`INSERT INTO films (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 812001, 'Northlight', 'Northlight', 'northlight', 1, ?, 1)`, folder)
	exec(`INSERT INTO series (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 200, 'Undertow', 'Undertow', 'undertow', 1, ?, 1)`, folder)
	exec(`INSERT INTO episodes (id, series_id, season_number, episode_number) VALUES (1, 1, 1, 1)`)
	mk := func(kind, name string, item int64) dbgen.MediaFile {
		t.Helper()
		mf, err := d.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: kind, ItemID: item, Path: folder + "/" + name, Size: 3, QualityID: 3,
			LanguagesJson: "[]", MediainfoJson: "{}", DateAdded: 1})
		if err != nil {
			t.Fatal(err)
		}
		return mf
	}
	film := mk("film", "Northlight (2024) [WEBDL-1080p].mkv", 1)
	if err := d.Q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: 1, FileID: &film.ID}); err != nil {
		t.Fatal(err)
	}
	ep := mk("episode", "Undertow - S01E01 [WEBDL-1080p].mkv", 1)
	exec(`UPDATE episodes SET file_id = ? WHERE id = 1`, ep.ID)
	f, _ := d.Q.GetFilm(ctx, 1)
	sr, _ := d.Q.GetSeries(ctx, 1)
	scan := func() (filmDropped, epDropped bool) {
		t.Helper()
		var err error
		if filmDropped, err = j.dropMissingFilmFile(ctx, f, film); err != nil {
			t.Fatal(err)
		}
		if epDropped, err = j.dropMissingEpisodeFile(ctx, sr, ep); err != nil {
			t.Fatal(err)
		}
		return filmDropped, epDropped
	}

	// Mid-move: both titles' turns are taken.
	unlockFilm, _ := items.TryLock("film", 1)
	unlockSeries, _ := items.TryLock("series", 1)
	fd, ed := scan()
	unlockFilm()
	unlockSeries()
	if fd || ed {
		t.Fatalf("the scan forgot the files of titles being moved: film %v, episode %v", fd, ed)
	}
	if got, _ := d.Q.GetFilm(ctx, 1); got.FileID == nil || *got.FileID != film.ID {
		t.Fatalf("the film's link was cleared mid-move: %v", got.FileID)
	}

	// The turns free and the files really gone: forgotten.
	if fd, ed = scan(); !fd || !ed {
		t.Fatalf("missing files weren't forgotten once the titles were free: film %v, episode %v", fd, ed)
	}
}
