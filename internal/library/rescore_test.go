package library

import (
	"context"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// TestRescoreFiles is audit R1-8 (field notes item 125): a file's
// custom-format score was frozen at grab time, so after a format or a
// profile's scores changed, upgrades were judged against a stale number.
// A change now has the files scored again, and the score kept is the one
// the current formats give.
func TestRescoreFiles(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	changes := 0
	p.OnScoresChanged = func(context.Context) { changes++ }
	prof, _ := p.DefaultFor(ctx, "film")
	film, err := p.DB.Q.CreateFilm(ctx, dbgen.CreateFilmParams{TmdbID: 1, Title: "Northlight", SortTitle: "Northlight", CleanTitle: "northlight", Monitored: 1,
		ProfileID: prof, Path: "/films/Northlight (2024)", MinimumAvailability: "released", GenresJson: "[]", AltTitlesJson: "[]", OriginalLanguage: "english", AddedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	mf, err := p.DB.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "film", ItemID: film.ID, Path: "/films/Northlight (2024)/Northlight (2024) [WEBDL-1080p].mkv",
		Size: 4 << 30, QualityID: int64(quality.WEBDL1080p.ID), SceneName: "Northlight.2024.1080p.WEB-DL.x265-GRP", LanguagesJson: `["english"]`, MediainfoJson: "{}", DateAdded: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.DB.Q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: film.ID, FileID: &mf.ID}); err != nil {
		t.Fatal(err)
	}

	// The owner adds an x265 format and scores it +250 on the film's profile.
	cf, err := p.SaveFormat(ctx, decision.CustomFormat{Name: "x265 (test)", Specs: []decision.FormatSpec{{Name: "x265", Implementation: decision.SpecReleaseTitle, Value: `\bx265\b`}}})
	if err != nil {
		t.Fatal(err)
	}
	pr, err := p.Get(ctx, prof)
	if err != nil {
		t.Fatal(err)
	}
	pr.FormatScores[cf.ID] = 250
	if _, err := p.Save(ctx, pr); err != nil {
		t.Fatal(err)
	}
	if changes != 2 {
		t.Errorf("a format and a profile saved: told %d times, want 2", changes)
	}
	n, err := p.RescoreFiles(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := p.DB.Q.GetMediaFile(ctx, mf.ID)
	if n != 1 || got.CfScore != 250 {
		t.Fatalf("rescored %d files, the film's file scores %d, want 1 and 250", n, got.CfScore)
	}
	// Nothing changed since: nothing is written.
	if n, _ := p.RescoreFiles(ctx, nil); n != 0 {
		t.Errorf("a second pass changed %d scores", n)
	}
}
