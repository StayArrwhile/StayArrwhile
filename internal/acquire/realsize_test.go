package acquire

import (
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// sizeCtx is a new install's engine for profile name: the default profiles,
// scored with the default video formats, and defs' size limits.
func sizeCtx(t *testing.T, name string, defs []decision.QualityDefinition) *decision.Context {
	t.Helper()
	profiles, scores := decision.DefaultProfiles()
	fmts := decision.DefaultVideoFormats()
	ids := map[string]int{}
	for i := range fmts {
		fmts[i].ID = i + 1
		ids[fmts[i].Name] = fmts[i].ID
	}
	ctx := &decision.Context{Formats: fmts, Definitions: map[int]decision.QualityDefinition{}, Settings: decision.DefaultSettings(), FreeSpace: -1}
	for _, d := range defs {
		ctx.Definitions[d.QualityID] = d
	}
	for _, p := range profiles {
		if p.Name == name {
			ctx.Profile = p
		}
	}
	if ctx.Profile.Name == "" {
		t.Fatalf("no default profile %q", name)
	}
	ctx.Profile.FormatScores = map[int]int{}
	for f, s := range scores[name] {
		ctx.Profile.FormatScores[ids[f]] = s
	}
	return ctx
}

// atReal is newMisfits for a release grabbed as grabbed whose real size is
// size, scored at that size and at the grabbed size as AtRealSize scores
// them, by the profile as it is.
func atReal(ctx *decision.Context, item decision.Item, grabbed decision.Decision, size int64) []decision.Misfit {
	c := grabbed.Candidate
	c.Size = size
	now := decision.Score(ctx, item, c)
	return newMisfits(ctx, item, baseline(judged{grabbed: grabbed, dctx: ctx, item: item}), size, now.Score, now.Formats)
}

func codesOf(ms []decision.Misfit) map[string]bool {
	out := map[string]bool{}
	for _, m := range ms {
		out[m.Code] = true
	}
	return out
}

// TestNewMisfitsAreWhatTheRealSizeBrings: a release grabbed on its page's
// size is judged again at its real one, and only what that size brings
// counts.
func TestNewMisfitsAreWhatTheRealSizeBrings(t *testing.T) {
	const gb = 1_000_000_000
	ctx := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	// grab is the release as grabbed on size, scored at it, carrying
	// refusals the owner went over.
	grab := func(size int64, refused ...string) decision.Decision {
		c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: size}
		at := decision.Score(ctx, film, c)
		d := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Languages: []string{"english"}, Score: at.Score, Formats: at.Formats}
		for _, code := range refused {
			d.Rejections = append(d.Rejections, decision.Rejection{Code: code, Permanent: true})
		}
		return d
	}
	scored := func(d decision.Decision, score int) decision.Decision { d.Score = score; return d }
	for _, tc := range []struct {
		name      string
		grabbed   decision.Decision
		real      int64
		wantCodes []string
	}{
		{"the page said 8.6 GB, it is 44.4 GB: over the size format", grab(8 << 30), 44_400_000_000, []string{decision.CodeScoreBelowMin}},
		{"the page gave no size, it is 44.4 GB", grab(0), 44_400_000_000, []string{decision.CodeScoreBelowMin}},
		{"the page said 10.5 GB, it is 11.0 GB: within the margin of the size format", grab(10_500_000_000), 11 * gb, nil},
		{"the page was right enough", grab(8 << 30), 8_600_000_000, nil},
		{"grabbed by hand over the same refusal", grab(44_400_000_000, decision.CodeScoreBelowMin), 44_400_000_000, nil},
		{"grabbed by hand over a low score, and the size scores it lower still", scored(grab(8<<30, decision.CodeScoreBelowMin), -100), 44_400_000_000,
			[]string{decision.CodeScoreBelowMin}},
		{"kept at 44.4 GB, and still 44.4 GB", grab(44_400_000_000, decision.CodeScoreBelowMin), 44_400_000_000, nil},
		{"kept at 44.4 GB, and it grows to 60 GB: over the limit, and more than was kept", grab(44_400_000_000, decision.CodeScoreBelowMin), 60 * gb,
			[]string{decision.CodeSizeTooLarge, decision.CodeScoreBelowMin}},
		{"grabbed by hand at 50 GB over the size limit, and it is 60 GB", grab(50*gb, decision.CodeSizeTooLarge, decision.CodeScoreBelowMin), 60 * gb,
			[]string{decision.CodeSizeTooLarge, decision.CodeScoreBelowMin}},
		{"the page said 8.6 GB, it is 60 GB: over Bluray-1080p's limit as well", grab(8 << 30), 60 * gb,
			[]string{decision.CodeScoreBelowMin, decision.CodeSizeTooLarge}},
	} {
		got := codesOf(atReal(ctx, film, tc.grabbed, tc.real))
		if len(got) != len(tc.wantCodes) {
			t.Errorf("%s: misfits %v, want %v", tc.name, got, tc.wantCodes)
			continue
		}
		for _, c := range tc.wantCodes {
			if !got[c] {
				t.Errorf("%s: misfits %v, want %v", tc.name, got, tc.wantCodes)
			}
		}
	}
}

// TestASeriesReleaseIsJudgedPerEpisode: a pack's real size is divided among
// its episodes, each held to one episode's runtime, as the episode files it
// will be imported as; a single episode is held to the same limit.
func TestASeriesReleaseIsJudgedPerEpisode(t *testing.T) {
	const gib = 1 << 30
	ctx := sizeCtx(t, decision.ProfileAny, decision.DefaultTVDefinitions())
	// Bluray-1080p for a 52-minute episode: at most 155 MB a minute, 8.5 GB.
	item := func(n int) decision.Item {
		it := decision.Item{Kind: "episode", Title: "Undertow", Year: 2025, Season: 1, RuntimeMin: 52 * n, OriginalLanguage: "english"}
		for i := 1; i <= n; i++ {
			it.Episodes = append(it.Episodes, i)
			it.EpisodeIDs = append(it.EpisodeIDs, int64(700+i))
		}
		return it
	}
	grab := func(title string, size int64) decision.Decision {
		return decision.Decision{Candidate: decision.Candidate{Title: title, Size: size}, Quality: quality.Bluray1080p, Languages: []string{"english"}}
	}
	pack, single := grab("Undertow.S01.1080p.BluRay.x264-GRP", 12*gib), grab("Undertow.S01E01.1080p.BluRay.x264-GRP", 2*gib)
	for _, tc := range []struct {
		name  string
		item  decision.Item
		grab  decision.Decision
		real  int64
		large bool
	}{
		{"a pack of six at 10 GiB each", item(6), pack, 60 * gib, true},
		{"a pack of six at 5 GiB each", item(6), pack, 30 * gib, false},
		{"one episode at 10 GiB", item(1), single, 10 * gib, true},
		{"one episode at 5 GiB", item(1), single, 5 * gib, false},
	} {
		got := codesOf(atReal(ctx, tc.item, tc.grab, tc.real))
		if got[decision.CodeSizeTooLarge] != tc.large || len(got) > 1 {
			t.Errorf("%s: misfits %v, want too large: %v", tc.name, got, tc.large)
		}
	}
}

// TestARefusalTakenAtTheGrabIsKeptOnlyWhileItHolds: the real size is kept
// with the release, and with it only the refusals the owner took that still
// cover it: a grab by hand over a 50 GB size refusal keeps it at 51 GB, not
// at 60 GB, so the import asks about the 60 GB one.
func TestARefusalTakenAtTheGrabIsKeptOnlyWhileItHolds(t *testing.T) {
	grabbed := decision.Decision{Candidate: decision.Candidate{Size: 50_000_000_000}, Score: -100,
		Rejections: []decision.Rejection{{Code: decision.CodeSizeTooLarge}, {Code: decision.CodeScoreBelowMin}, {Code: decision.CodeQualityNotAllowed}}}
	for _, c := range []struct {
		name  string
		size  int64
		score int
		want  []string
	}{
		{"as big, scoring the same", 51_000_000_000, -100, []string{decision.CodeSizeTooLarge, decision.CodeScoreBelowMin, decision.CodeQualityNotAllowed}},
		{"bigger", 60_000_000_000, -100, []string{decision.CodeQualityNotAllowed}},
		{"scoring lower", 50_000_000_000, -10100, []string{decision.CodeSizeTooLarge, decision.CodeQualityNotAllowed}},
	} {
		var got []string
		for _, r := range stillTaken(grabbed, c.size, c.score, nil) {
			got = append(got, r.Code)
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: kept %v, want %v", c.name, got, c.want)
		}
	}
}
