package decision

import (
	"slices"
	"testing"
)

// A film with no runtime yet (TMDB has none for a title just announced) had
// no size limits: a 300 GB and a 50 MB Bluray-1080p were both taken (grab
// audit H2). Its limits are judged over the runtimes it likely has.
func TestATitleWithNoRuntimeKeepsItsSizeLimits(t *testing.T) {
	ctx := ctxFor(t, profile("HD-1080p"))
	ctx.Profile.FormatScores = map[int]int{}
	film := northlight
	film.RuntimeMin = 0
	episode := Item{Kind: "episode", Title: "Undertow", Season: 1, Episodes: []int{3}, EpisodeIDs: []int64{103}, Label: "S01E03", OriginalLanguage: "english"}
	tv := ctxFor(t, profile("HD-1080p"))
	tv.Profile.FormatScores = map[int]int{}
	tv.Definitions = map[int]QualityDefinition{}
	for _, d := range DefaultTVDefinitions() {
		tv.Definitions[d.QualityID] = d
	}
	for _, tc := range []struct {
		name  string
		ctx   *Context
		item  Item
		title string
		gb    float64
		code  string
		says  string
	}{
		{"a 300 GB film", ctx, film, "Northlight.2024.1080p.BluRay.x264-GRP", 300, CodeSizeTooLarge,
			"Too large: 300.0 GB is over the 70.3 GB limit for Bluray-1080p on a film whose runtime isn't known (taken as 180 minutes, the longest likely)"},
		{"a 50 MB film", ctx, film, "Northlight.2024.1080p.BluRay.x264-GRP", 0.05, CodeSizeTooSmall,
			"Too small: 51.2 MB is under the 3.0 GB minimum for Bluray-1080p on a film whose runtime isn't known (taken as 60 minutes, the shortest likely)"},
		{"a real film of any likely length", ctx, film, "Northlight.2024.1080p.BluRay.x264-GRP", 9, "", ""},
		{"a 30 GB episode", tv, episode, "Undertow.S01E03.1080p.WEB-DL.DDP5.1.H.264-NTb", 30, CodeSizeTooLarge,
			"Too large: 30.0 GB is over the 8.9 GB limit for WEBDL-1080p on 1 episode whose runtime isn't known (taken as 70 min each, the longest likely)"},
		{"a real episode", tv, episode, "Undertow.S01E03.1080p.WEB-DL.DDP5.1.H.264-NTb", 1.4, "", ""},
		// A cartoon's 7-minute episode is about 60 MB: taken whether its runtime is known or not.
		{"a 62 MB episode of a 7-minute show", tv, func() Item { e := episode; e.RuntimeMin = 7; return e }(),
			"Undertow.S01E03.1080p.WEB.H265-GRP", 62.0 / 1024, "", ""},
		{"a 62 MB episode whose runtime isn't known", tv, episode, "Undertow.S01E03.1080p.WEB.H265-GRP", 62.0 / 1024, "", ""},
		{"a 3 MB episode whose runtime isn't known", tv, episode, "Undertow.S01E03.1080p.WEB-DL.DDP5.1.H.264-NTb", 3.0 / 1024, CodeSizeTooSmall,
			"Too small: 3.0 MB is under the 20.0 MB minimum for WEBDL-1080p on 1 episode whose runtime isn't known (taken as 5 min each, the shortest likely)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := one(t, tc.ctx, tc.item, cand(tc.title, size(tc.gb)))
			if tc.code == "" {
				if d.Has(CodeSizeTooLarge) || d.Has(CodeSizeTooSmall) {
					t.Fatalf("refused for its size: %v", messages(d))
				}
				return
			}
			if !d.Has(tc.code) || !slices.ContainsFunc(d.Rejections, func(r Rejection) bool { return r.Message == tc.says }) {
				t.Errorf("rejections %v, want %s saying %q", messages(d), tc.code, tc.says)
			}
		})
	}
}
