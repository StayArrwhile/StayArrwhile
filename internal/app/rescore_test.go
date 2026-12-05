package app_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// A custom format, then the profile's score for it: the library's files
// are scored again with each, and end at the last (audit R1-8; item 159
// A-2 for a change saved while a re-score runs, in rescore_internal_test).
func TestAFormatChangeScoresTheLibraryAgain(t *testing.T) {
	h := boot(t, t.TempDir())
	createOwner(t, h.client())
	a := h.app
	ctx := context.Background()
	prof, err := a.Profiles.DefaultFor(ctx, "film")
	if err != nil {
		t.Fatal(err)
	}
	var files []int64
	if err := a.DB.Tx(ctx, func(q *dbgen.Queries) error {
		for i := range 3 {
			film, err := q.CreateFilm(ctx, dbgen.CreateFilmParams{TmdbID: int64(812100 + i), Title: fmt.Sprintf("Northlight %d", i), SortTitle: fmt.Sprintf("northlight %d", i),
				CleanTitle: fmt.Sprintf("northlight%d", i), Monitored: 1, ProfileID: prof, Path: fmt.Sprintf("/media/films/Northlight %d (2024)", i),
				MinimumAvailability: "released", GenresJson: "[]", AltTitlesJson: "[]", OriginalLanguage: "english", AddedAt: 1})
			if err != nil {
				return err
			}
			mf, err := q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "film", ItemID: film.ID, Path: fmt.Sprintf("/media/films/Northlight %d (2024)/Northlight %d (2024).mkv", i, i),
				Size: 4 << 30, QualityID: int64(quality.WEBDL1080p.ID), SceneName: "Northlight.2024.1080p.WEB-DL.x265-GRP", LanguagesJson: `["english"]`, MediainfoJson: "{}", DateAdded: 1})
			if err != nil {
				return err
			}
			files = append(files, mf.ID)
			if err := q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: film.ID, FileID: &mf.ID}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	idle := func() {
		t.Helper()
		waitFor(t, "the re-score", 20*time.Second, func() bool {
			jobs, err := a.Jobs.Active(ctx)
			if err != nil {
				return false
			}
			for _, j := range jobs {
				if j.Kind == "rescore_files" {
					return false
				}
			}
			return true
		})
	}
	cf, err := a.Profiles.SaveFormat(ctx, decision.CustomFormat{Name: "x265", Specs: []decision.FormatSpec{{Name: "x265", Implementation: decision.SpecReleaseTitle, Value: `\bx265\b`}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, score := range []int{100, 1500} {
		pr, err := a.Profiles.Get(ctx, prof)
		if err != nil {
			t.Fatal(err)
		}
		pr.FormatScores[cf.ID] = score
		if _, err := a.Profiles.Save(ctx, pr); err != nil {
			t.Fatal(err)
		}
	}
	idle()
	for _, id := range files {
		mf, err := a.DB.Q.GetMediaFile(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if mf.CfScore != 1500 {
			t.Errorf("file %d scores %d, want 1500, the profile's score now", id, mf.CfScore)
		}
	}
}
