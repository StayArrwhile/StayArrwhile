package library

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestExistingSourceGuessed: a library file's source is known when its
// release name or its own name says it, and a guess otherwise, so a
// release that names no source may replace only a file that doesn't
// either (decision.ExistingFile.SourceGuessed).
func TestExistingSourceGuessed(t *testing.T) {
	for _, c := range []struct {
		name    string
		mf      dbgen.MediaFile
		guessed bool
	}{
		{"the release name says", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024).mkv",
			SceneName: "Northlight.2024.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1-GRP"}, false},
		{"the file's name says", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024) [Remux-1080p].mkv"}, false},
		{"a Windows path", dbgen.MediaFile{Kind: "film", Path: `C:\Users\you\Films\Northlight (2024)\Northlight (2024) [WEBDL-1080p].mkv`}, false},
		{"an episode", dbgen.MediaFile{Kind: "episode", Path: "/tv/Undertow/Season 01/Undertow - S01E01 [HDTV-720p].mkv"}, false},
		{"only a resolution", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight.2024.720p.x264-GRP.mkv",
			SceneName: "Northlight.2024.720p.x264-GRP"}, true},
		{"nothing at all", dbgen.MediaFile{Kind: "film", Path: "/films/Northlight (2024)/Northlight (2024).mkv"}, true},
	} {
		if got := ExistingFromRow(c.mf).SourceGuessed; got != c.guessed {
			t.Errorf("%s: source guessed %v, want %v", c.name, got, c.guessed)
		}
	}
}
