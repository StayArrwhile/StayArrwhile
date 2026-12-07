package library

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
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
		// Renamed by the app: the new name carries the guessed quality, so
		// the release name alone decides.
		{"renamed, the release name gives no source", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024) [HDTV-2160p].mkv",
			SceneName: "Northlight.2024.2160p.x265-GRP", QualityID: q(quality.HDTV2160p)}, true},
		{"renamed, grabbed as a .mkv name", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024) [WEBDL-2160p].mkv",
			SceneName: "Northlight.2024.2160p.x265-GRP.mkv", QualityID: q(quality.WEBDL2160p)}, true},
		{"renamed, the quality came from the downloaded file's own name", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024) [WEBDL-2160p].mkv",
			SceneName: "Northlight.2024.2160p.x265-GRP", QualityID: q(quality.WEBDL2160p)}, false},
		{"renamed, no release name (an *arr import)", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024) [HDTV-2160p].mkv",
			QualityID: q(quality.HDTV2160p)}, false},
		// Found on disk reads a file's quality from its whole name, its
		// extension too, and keeps the name without it: while the file still
		// has that name, its extension is read with it.
		{"added from Found on disk, the quality its extension guesses", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight.2024.2160p.x265-GRP.mkv",
			SceneName: "Northlight.2024.2160p.x265-GRP", QualityID: q(quality.WEBDL2160p)}, true},
		{"added from Found on disk, an episode", dbgen.MediaFile{Kind: "episode", Path: "/tv/Undertow/Season 01/Undertow.S01E01.2160p.x265-GRP.mkv",
			SceneName: "Undertow.S01E01.2160p.x265-GRP", QualityID: int64(parser.ParseEpisodeQuality("Undertow.S01E01.2160p.x265-GRP.mkv").Quality.ID)}, true},
		{"added from Found on disk, a quality from its folder", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight.2024.2160p.x265-GRP.mkv",
			SceneName: "Northlight.2024.2160p.x265-GRP", QualityID: q(quality.Bluray2160p)}, false},
		// A download with no grab record keeps its title, an extension and
		// all: its quality is read without the extension.
		{"a release name that ends in its extension", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024) [HDTV-2160p].mkv",
			SceneName: "Northlight.2024.2160p.x265-GRP.mkv", QualityID: q(quality.HDTV2160p)}, true},
	} {
		if got := existingFromRow(c.mf).SourceGuessed; got != c.guessed {
			t.Errorf("%s: source guessed %v, want %v", c.name, got, c.guessed)
		}
	}
}

// TestGuessedFileBelowCutoff: a 2160p file whose source is a guess counts
// just below Bluray-1080p, so in Any (cutoff Bluray-1080p) it is still
// below the cutoff and the upgrade search looks for a true copy; a 2160p
// file whose source is named meets the cutoff as before.
func TestGuessedFileBelowCutoff(t *testing.T) {
	profiles, _ := decision.DefaultProfiles()
	var anyProfile decision.Profile
	for _, p := range profiles {
		if p.Name == decision.ProfileAny {
			anyProfile = p
		}
	}
	for _, path := range []string{"Northlight.2024.2160p.x265-GRP.mkv", "Northlight (2024) [HDTV-2160p].mkv"} {
		guessed := dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/" + path,
			SceneName: "Northlight.2024.2160p.x265-GRP", QualityID: int64(quality.HDTV2160p.ID)}
		if decision.CutoffMet(anyProfile, ptr(existingFromRow(guessed))) {
			t.Errorf("a guessed 2160p file, %s, meets Any's Bluray-1080p cutoff", path)
		}
		if !CutoffSourceGuessed("film", guessed.SceneName, guessed.Path, guessed.QualityID) {
			t.Errorf("the cutoff check doesn't see %s as a guess", path)
		}
	}
	if CutoffSourceGuessed("film", "Northlight.2024.1080p.x264-GRP", "/films/Northlight.2024.1080p.x264-GRP.mkv", int64(quality.HDTV1080p.ID)) {
		t.Error("the cutoff check reads a 1080p file's name")
	}
	named := dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024) [WEBDL-2160p].mkv",
		SceneName: "Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", QualityID: int64(quality.WEBDL2160p.ID)}
	if !decision.CutoffMet(anyProfile, ptr(existingFromRow(named))) {
		t.Error("a named WEBDL-2160p file doesn't meet Any's Bluray-1080p cutoff")
	}
}

func ptr[T any](v T) *T { return &v }
