package decision

import (
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// TestIsUpgradeOfAGuess: the importer's upgrade check (IsUpgradeOf) ranks a
// 2160p whose source is a guess as the engine does, so a finished download
// the engine would have refused doesn't replace the file: on a profile
// whose cutoff is above Bluray-1080p, a guessed 2160p doesn't replace a true
// Bluray-1080p (it ranks just below) nor a WEB-DL 1080p (its source is
// known), and a true Bluray-1080p replaces a guessed 2160p file.
func TestIsUpgradeOfAGuess(t *testing.T) {
	p := profile(ProfileAny)
	p.Cutoff = quality.Remux2160p.ID // an owner's "1080p or 4K, up to Remux-2160p"
	v1 := quality.Revision{Version: 1}
	known := func(q quality.Quality) *ExistingFile { return &ExistingFile{QualityID: q.ID, Revision: v1} }
	guess := func(q quality.Quality) *ExistingFile {
		return &ExistingFile{QualityID: q.ID, Revision: v1, SourceGuessed: true}
	}
	for _, c := range []struct {
		what    string
		e       *ExistingFile
		q       quality.Quality
		guessed bool
		want    bool
	}{
		{"a guessed 2160p over a true Bluray-1080p", known(quality.Bluray1080p), quality.HDTV2160p, true, false},
		{"a guessed 2160p over a known WEB-DL 1080p", known(quality.WEBDL1080p), quality.HDTV2160p, true, false},
		{"a named HDTV-2160p over a true Bluray-1080p", known(quality.Bluray1080p), quality.HDTV2160p, false, true},
		{"a true Bluray-1080p over a guessed 2160p file", guess(quality.HDTV2160p), quality.Bluray1080p, false, true},
		{"a guessed 2160p over a guessed 1080p file", guess(quality.HDTV1080p), quality.HDTV2160p, true, true},
		{"a WEB-DL 1080p over a guessed 2160p file", guess(quality.HDTV2160p), quality.WEBDL1080p, false, false},
	} {
		if got := IsUpgradeOf(p, c.e, c.q.ID, c.guessed, 0, v1, "", false, PropersPreferAndUpgrade); got != c.want {
			t.Errorf("%s: upgrade %v, want %v", c.what, got, c.want)
		}
	}
}
