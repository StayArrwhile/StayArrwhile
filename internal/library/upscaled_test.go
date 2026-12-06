package library

import (
	"context"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// TestScoreFileUpscaled: a library file is scored as an upscale (or, in a
// film profile, as interpolated) by the release name it was imported with
// or, when there is none, by its file name, as the files are scored again
// after a change; a true copy, a film with the word in its title, or one
// shot at a high frame rate, isn't.
func TestScoreFileUpscaled(t *testing.T) {
	ctx := context.Background()
	p := testProfiles(t)
	if err := p.EnsureDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	ps := byName(t, p)
	for _, tc := range []struct {
		profile, scene, path string
		refused              bool
	}{
		{decision.ProfileUHD2160p, "The.Matrix.Reloaded.2003.Open.Matte.2160P.Ai Upscaled.WEB-DL.60FPS.AV1.SDR.EngSubs.DTS5.1.Marjenbo",
			"/films/The Matrix Reloaded (2003)/The Matrix Reloaded (2003) [WEBDL-2160p].mkv", true},
		{decision.ProfileUHD2160p, "",
			"/films/The Matrix Reloaded (2003)/The.Matrix.Reloaded.2003.Open.Matte.2160P.Ai Upscaled.WEB-DL.60FPS.AV1.SDR.EngSubs.DTS5.1.Marjenbo.mkv", true},
		{decision.ProfileUHD2160p, "", "/films/Cars (2006)/Cars (2006) 2160P.Ai Upscaled.OpenMatte.WEB-DL.60FPS.H265.SDR.DTS5.1.EngSubs_Marjenbo.mkv", true},
		{decision.ProfileAny, "", "/films/Cars (2006)/Cars (2006) [2160p AI Upscale].mkv", true},
		{decision.ProfileUHD2160p, "", "/films/Northlight (2024)/Northlight (2024) [WEBDL-2160p][h265]-FLUX.mkv", false},
		{decision.ProfileHD1080p, "", "/films/Upscale Living (2019)/Upscale.Living.2019.1080p.BluRay.x264-GRP.mkv", false},
		{decision.ProfileHD1080p, "", "/films/Northlight (2024)/Northlight.2024.1080p.BluRay.60fps.x264-GRP.mkv", true},
		{decision.ProfileUHD2160p, "", "/films/Gemini Man (2019)/Gemini.Man.2019.HFR.60fps.2160p.UHD.BluRay.x265-GRP.mkv", false},
	} {
		dctx, err := p.Context(ctx, int64(ps[tc.profile].ID), "auto")
		if err != nil {
			t.Fatal(err)
		}
		score := ScoreFile(dctx, dbgen.ListFilesForScoringRow{Kind: "film", Path: tc.path, SceneName: tc.scene,
			QualityID: int64(quality.WEBDL2160p.ID), LanguagesJson: `["english"]`, Size: 20 << 30, OriginalLanguage: "english"})
		if got := score <= decision.ScoreUpscaled+1000; got != tc.refused {
			t.Errorf("%s %q: score %d, refused %v, want %v", tc.profile, tc.scene+tc.path, score, got, tc.refused)
		}
	}
}
