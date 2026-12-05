package decision

import (
	"slices"
	"testing"
)

// TestDubWithAnEpisodeTitleIsTheWrongLanguage is item 158 Q-1: an episode
// title before a language tag ("Pilot.German.1080p") hid the tag, so the
// release read as the series' original language and a German dub passed
// an English profile. A title that only contains a language word ("The
// Chinese Restaurant") still isn't read as one.
func TestDubWithAnEpisodeTitleIsTheWrongLanguage(t *testing.T) {
	p := profile("HD-1080p")
	p.Language = "english"
	p.FormatScores = map[int]int{}
	ctx := &Context{Now: now, Profile: p, Definitions: defs(), DelayProfiles: []DelayProfile{DefaultDelayProfile()},
		Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
	it := Item{Kind: "episode", Title: "Show", Season: 1, Episodes: []int{1}, EpisodeIDs: []int64{101}, Label: "S01E01", OriginalLanguage: "english"}
	for _, c := range []struct {
		title string
		wrong bool
	}{
		{"Show.S01E01.German.1080p.WEB.h264-GRP", true},
		{"Show.S01E01.Pilot.German.1080p.WEB.h264-GRP", true},
		{"Show.S01E01.Der.Titel.German.1080p.WEB.h264-GRP", true},
		{"Show.S01E01.The.Chinese.Restaurant.1080p.WEB.h264-GRP", false},
		{"Show.S01E01.Spit.and.Polish.1080p.WEB.h264-GRP", false},
	} {
		d := one(t, ctx, it, cand(c.title, size(2)))
		if got := slices.Contains(codes(d), CodeWrongLanguage); got != c.wrong {
			t.Errorf("%s: languages %v, codes %v; wrong language %v, want %v", c.title, d.Languages, codes(d), got, c.wrong)
		}
	}
}
