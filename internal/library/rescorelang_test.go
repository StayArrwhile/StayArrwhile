package library

import (
	"context"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// TestRescoreJudgesNoHeldFileByAGuess is item 174's point 5. A held file
// whose name says no language is scored again as a grab scores its name
// (custom formats read it as the original language, as Radarr does), so
// the score kept is the one a search compares upgrades against, and no
// loop of "upgrades" starts; and nothing marks it the wrong language: the
// profile's language rule judges releases, never a file already held.
func TestRescoreJudgesNoHeldFileByAGuess(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	orig, err := decision.ParseFormatJSON([]byte(`{"name":"Language: Original","specifications":[{"name":"Original Language","implementation":"LanguageSpecification","negate":false,"required":false,"fields":{"value":-2}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	cf, err := p.SaveFormat(ctx, orig)
	if err != nil {
		t.Fatal(err)
	}
	prof, _ := p.DefaultFor(ctx, "film")
	pr, err := p.Get(ctx, prof)
	if err != nil {
		t.Fatal(err)
	}
	pr.Language = "english"
	pr.FormatScores[cf.ID] = 10
	if _, err := p.Save(ctx, pr); err != nil {
		t.Fatal(err)
	}
	// Tidehouse: Korean, spoken in Korean (as Parasite is); its file's name
	// says no language.
	film, err := p.DB.Q.CreateFilm(ctx, dbgen.CreateFilmParams{TmdbID: 812041, Title: "Tidehouse", SortTitle: "Tidehouse", CleanTitle: "tidehouse",
		Year: 2019, Runtime: 132, Monitored: 1, ProfileID: prof, Path: "/films/Tidehouse (2019)", MinimumAvailability: "released", GenresJson: "[]",
		AltTitlesJson: "[]", OriginalLanguage: "korean", SpokenLanguagesJson: `["korean"]`, AddedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	const name = "Tidehouse.2019.1080p.BluRay.x264-SPARKS"
	mf, err := p.DB.Q.CreateMediaFile(ctx, dbgen.CreateMediaFileParams{Kind: "film", ItemID: film.ID, Path: "/films/Tidehouse (2019)/Tidehouse (2019) [Bluray-1080p].mkv",
		Size: 9 << 30, QualityID: int64(quality.Bluray1080p.ID), SceneName: name, LanguagesJson: "[]", MediainfoJson: "{}", DateAdded: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.DB.Q.SetFilmFile(ctx, dbgen.SetFilmFileParams{ID: film.ID, FileID: &mf.ID}); err != nil {
		t.Fatal(err)
	}

	if _, err := p.RescoreFiles(ctx, nil); err != nil {
		t.Fatal(err)
	}
	got, _ := p.DB.Q.GetMediaFile(ctx, mf.ID)
	dctx, err := p.Context(ctx, prof, "auto")
	if err != nil {
		t.Fatal(err)
	}
	dctx.Now = time.Now()
	grab := decision.Score(dctx, decision.Item{Kind: "film", ID: film.ID, Title: "Tidehouse", Year: 2019, RuntimeMin: 132,
		OriginalLanguage: "korean", SpokenLanguages: []string{"korean"}}, decision.Candidate{Title: name, Size: 9 << 30})
	if got.CfScore != 10 || int64(grab.Score) != got.CfScore {
		t.Fatalf("the held file scores %d, a grab of its name %d; want both 10 (Language: Original, as in Radarr)", got.CfScore, grab.Score)
	}
	if f, _ := p.DB.Q.GetFilm(ctx, film.ID); f.FileID == nil || *f.FileID != mf.ID {
		t.Fatalf("the film lost its file: %v", f.FileID)
	}
}
