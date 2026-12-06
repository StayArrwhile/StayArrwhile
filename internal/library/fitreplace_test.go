package library

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Files added from Found on disk are kept as they are (KeepTitle). Only the
// ones that didn't fit already were: one that fitted then and stops
// fitting later was offered for a replace like any other.
func TestAFileKeptWhileItFitsIsStillKeptWhenItStopsFitting(t *testing.T) {
	w := newFitWorld(t)
	film, file := w.film(decision.ProfileHDSpaceSaver, 129, "Northlight.2024.1080p.BluRay.x264-SPARKS", quality.Bluray1080p, 8<<30, "")
	w.check()
	if f := w.fit(file); f != nil {
		t.Fatalf("setup: the 8 GiB file doesn't fit: %s", texts(f))
	}
	if err := w.p.KeepTitle(w.ctx, "film", film.ID); err != nil {
		t.Fatal(err)
	}
	if f := w.fit(file); f != nil {
		t.Fatalf("a kept file that fits is shown as not fitting: %s", texts(f))
	}
	// The file turns out to be 42.4 GB (read again): over the size format.
	if _, err := w.p.DB.SQL.ExecContext(w.ctx, `UPDATE media_files SET size = ? WHERE id = ?`, int64(42_390_678_232), file); err != nil {
		t.Fatal(err)
	}
	w.check()
	f := w.fit(file)
	if f == nil {
		t.Fatal("setup: the file fits at 42.4 GB")
	}
	if !f.Kept {
		t.Fatalf("a file added from Found on disk, kept, is open to a replace once it stops fitting: %s", texts(f))
	}
	// Stop keeping it: an ordinary file that doesn't fit.
	if n, err := w.p.SetKept(w.ctx, []int64{file}, false); err != nil || n != 1 {
		t.Fatalf("unkeep: %d %v", n, err)
	}
	if f := w.fit(file); f == nil || f.Kept {
		t.Fatalf("after unkeeping: %+v", f)
	}
}

// fit_replaced was keyed by the file's row id, which SQLite hands out
// again: once the file was gone, the next file to take the id inherited the
// record ("Replaced on … from …").
func TestAReplaceRecordDoesntPassToAFileThatTakesItsID(t *testing.T) {
	w := newFitWorld(t)
	film, file := w.film(decision.ProfileHDSpaceSaver, 129, "Northlight.2024.1080p.BluRay.x264-SPARKS", quality.Bluray1080p, 8<<30, "")
	if err := RecordReplaced(w.ctx, w.p.DB.Q, file, "film", film.ID, 1, "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", nil); err != nil {
		t.Fatal(err)
	}
	if rp, err := w.p.LatestReplaced(w.ctx, "film", film.ID); err != nil || rp == nil || rp.FileID != file {
		t.Fatalf("setup: the record = %+v %v", rp, err)
	}
	// The file goes (the film's files deleted); a new one takes its id.
	if err := w.p.DB.Q.DeleteMediaFile(w.ctx, file); err != nil {
		t.Fatal(err)
	}
	next := w.file("film", film.ID, "Northlight.2024.2160p.UHD.BluRay.x265-GRP", quality.Bluray2160p, 20<<30, "")
	if err := w.p.DB.Q.SetFilmFile(w.ctx, dbgen.SetFilmFileParams{ID: film.ID, FileID: &next}); err != nil {
		t.Fatal(err)
	}
	if next != file {
		t.Skipf("the id wasn't handed out again (%d, then %d)", file, next)
	}
	rp, err := w.p.LatestReplaced(w.ctx, "film", film.ID)
	if err != nil || rp == nil {
		t.Fatalf("the record is gone with the file: %+v %v", rp, err)
	}
	if rp.FileID == next {
		t.Fatalf("the new file (id %d) inherits the replaced one's record: from %s", next, rp.FromRelease)
	}
}
