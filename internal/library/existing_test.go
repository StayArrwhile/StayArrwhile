package library

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// TestExistingSourceGuessed: a library file's source is known when its
// release name or its own name says it, or when its quality came from
// elsewhere (the grab, Radarr, its folder) rather than from what its name
// would guess; otherwise it is a guess, and a 2160p release that names no
// source may replace only such a file (decision.ExistingFile.SourceGuessed).
func TestExistingSourceGuessed(t *testing.T) {
	q := func(x quality.Quality) int64 { return int64(x.ID) }
	for _, c := range []struct {
		name    string
		mf      dbgen.MediaFile
		guessed bool
	}{
		{"the release name says", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024).mkv",
			SceneName: "Northlight.2024.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1-GRP", QualityID: q(quality.Remux1080p)}, false},
		{"the file's name says", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024) [Remux-1080p].mkv",
			QualityID: q(quality.Remux1080p)}, false},
		{"a Windows path", dbgen.MediaFile{Kind: "film", Path: `C:\Users\you\Films\Northlight (2024)\Northlight (2024) [WEBDL-1080p].mkv`,
			QualityID: q(quality.WEBDL1080p)}, false},
		{"an episode", dbgen.MediaFile{Kind: "episode", Path: "/tv/Undertow/Season 01/Undertow - S01E01 [HDTV-720p].mkv",
			QualityID: q(quality.HDTV720p)}, false},
		{"only a resolution, and the quality it guesses", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight.2024.720p.x264-GRP.mkv",
			SceneName: "Northlight.2024.720p.x264-GRP", QualityID: q(quality.HDTV720p)}, true},
		{"nothing at all, and the quality its extension guesses", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024).mkv",
			QualityID: q(quality.WEBDL720p)}, true},
		// The quality came from Radarr (or the grab), not from the name:
		// known, so a guessed 2160p doesn't replace it.
		{"a bare name with a quality from elsewhere", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024).mkv",
			QualityID: q(quality.Remux1080p)}, false},
		{"only a resolution, with a quality from elsewhere", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight.2024.1080p.x264-GRP.mkv",
			QualityID: q(quality.Bluray1080p)}, false},
	} {
		if got := ExistingFromRow(c.mf).SourceGuessed; got != c.guessed {
			t.Errorf("%s: source guessed %v, want %v", c.name, got, c.guessed)
		}
	}
}
