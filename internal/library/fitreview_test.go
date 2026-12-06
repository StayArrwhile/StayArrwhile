package library

// The library's fit pass against what a sign-off review found it got
// wrong: each test failed before its fix.

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// A file replaced or deleted while the pass is still going (an import, the
// owner's Delete file): its verdict was written for a file that was gone,
// the foreign key refused it, and the whole batch failed with the job.
func TestFitPassOutlivesAFileGoneMidPass(t *testing.T) {
	w := newFitWorld(t)
	_, first := w.film(decision.ProfileHDSpaceSaver, 129, "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", quality.Bluray1080p, 42_390_678_232, "")
	_, second := w.film(decision.ProfileHDSpaceSaver, 129, "Glass.Harbour.2025.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", quality.Bluray1080p, 42_390_678_232, "")
	gone := false
	_, err := w.p.CheckFiles(w.ctx, 0, func(done, total int) {
		if gone {
			return
		}
		gone = true
		// What an import replacing the film's file does (DeleteMediaFile).
		for _, id := range []int64{first, second} {
			if err := w.p.DB.Q.DeleteMediaFile(w.ctx, id); err != nil {
				t.Fatal(err)
			}
		}
	})
	if err != nil {
		t.Fatalf("a file replaced while the pass ran failed the whole pass: %v", err)
	}
}

// media_files ids are reused (INTEGER PRIMARY KEY, no AUTOINCREMENT): an
// import that replaces the newest file deletes its row and creates the new
// one under the same id. A pass that read the old file must not write the
// old file's verdict onto the replacement.
func TestFitPassDoesntGiveAReplacementTheOldFilesVerdict(t *testing.T) {
	w := newFitWorld(t)
	film, old := w.film(decision.ProfileHDSpaceSaver, 129, "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", quality.Bluray1080p, 42_390_678_232, "")
	var replacement int64
	_, err := w.p.CheckFiles(w.ctx, 0, func(done, total int) {
		if replacement != 0 {
			return
		}
		// importFilm's transaction: the old record goes, the new one comes.
		if err := w.p.DB.Q.DeleteMediaFile(w.ctx, old); err != nil {
			t.Fatal(err)
		}
		replacement = w.file("film", film.ID, "Northlight.2024.1080p.BluRay.x264-SPARKS", quality.Bluray1080p, 8<<30, "")
		if err := w.p.DB.Q.SetFilmFile(w.ctx, dbgen.SetFilmFileParams{ID: film.ID, FileID: &replacement}); err != nil {
			t.Fatal(err)
		}
	})
	if err != nil {
		t.Fatalf("the pass: %v", err)
	}
	if replacement != old {
		t.Skipf("the id wasn't reused (%d, then %d)", old, replacement)
	}
	if f := w.fit(replacement); f != nil {
		t.Fatalf("the 8 GiB replacement carries the replaced file's verdict: %s", texts(f))
	}
	var score int64
	if err := w.p.DB.SQL.QueryRowContext(w.ctx, `SELECT cf_score FROM media_files WHERE id = ?`, replacement).Scan(&score); err != nil {
		t.Fatal(err)
	}
	if score < -1000 {
		t.Fatalf("the replacement carries the replaced file's score: %d", score)
	}
}

// "Import anyway" keeps a file (kept = 1) so it is never offered for a
// replace. The row, and kept with it, went as soon as the file fitted for a
// moment (the owner set the format's score to 0 to try something, or a
// refresh changed the runtime), so when the reasons came back the file was
// an ordinary misfit again.
func TestFitKeepsAKeptFileKeptWhenTheReasonsGoAndComeBack(t *testing.T) {
	w := newFitWorld(t)
	_, file := w.film(decision.ProfileHDSpaceSaver, 129, "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", quality.Bluray1080p, 42_390_678_232, "")
	w.check()
	// The owner's Import anyway (importer.keepMisfit writes the same row).
	if err := w.p.DB.Q.UpsertMisfit(w.ctx, dbgen.UpsertMisfitParams{FileID: file, ReasonsJson: `[]`, CheckedAt: 1, Kept: 1}); err != nil {
		t.Fatal(err)
	}
	w.check()
	if f := w.fit(file); f == nil || !f.Kept {
		t.Fatalf("setup: the file isn't kept: %+v", f)
	}
	score := func(n int) {
		pr, err := w.p.Get(w.ctx, w.prof[decision.ProfileHDSpaceSaver])
		if err != nil {
			t.Fatal(err)
		}
		fmts, _ := w.p.Formats(w.ctx)
		for _, f := range fmts {
			if f.Name == decision.FormatOver10GB {
				pr.FormatScores[f.ID] = n
			}
		}
		if _, err := w.p.Save(w.ctx, pr); err != nil {
			t.Fatal(err)
		}
		w.check()
	}
	score(0)
	if f := w.fit(file); f != nil {
		t.Fatalf("a kept file that fits is shown as not fitting: %s", texts(f))
	}
	if n, err := (&Films{DB: w.p.DB}).MisfitCount(w.ctx, false, nil); err != nil || n != 0 {
		t.Fatalf("a kept file that fits is counted: %d %v", n, err)
	}
	score(-10000)
	f := w.fit(file)
	if f == nil {
		t.Fatal("setup: the file fits after the score came back")
	}
	if !f.Kept {
		t.Fatalf("the file the owner kept is an ordinary misfit again (open to a replace): %s", texts(f))
	}
}
