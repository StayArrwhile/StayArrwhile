package library

import (
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestAFilesGroupFallsBackToItsRelease: a file imported before v0.4.5 kept
// the group its own name gave, none for a video named without it; the
// release it came from (its scene name) names the group, so a repack by that
// group still counts for it.
func TestAFilesGroupFallsBackToItsRelease(t *testing.T) {
	for _, c := range []struct {
		name string
		mf   dbgen.MediaFile
		want string
	}{
		{"recorded", dbgen.MediaFile{Kind: "film", ReleaseGroup: "GRP", SceneName: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-OTHER"}, "GRP"},
		{"a film's, from its release", dbgen.MediaFile{Kind: "film", SceneName: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP"}, "GRP"},
		{"an episode's, from its pack", dbgen.MediaFile{Kind: "episode", SceneName: "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP"}, "GRP"},
		{"none to go by", dbgen.MediaFile{Kind: "film"}, ""},
	} {
		if got := ExistingFromRow(c.mf).ReleaseGroup; got != c.want {
			t.Errorf("%s: group %q, want %q", c.name, got, c.want)
		}
	}
}
