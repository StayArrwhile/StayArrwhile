package decision

import (
	"slices"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// An unknown size is refused only where the profile limits size; with no
// size rule it passes, as in Radarr (the corpus, sizeformat.jsonl, has the
// factory cases).
func TestAnUnknownSizeIsRefusedOnlyWhereSizeIsLimited(t *testing.T) {
	title := "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb"
	over := CustomFormat{ID: 50, Name: "Size: over 10 GB", Specs: []FormatSpec{{Name: "Over 10 GB", Implementation: SpecSize, Min: 10}}}
	under := CustomFormat{ID: 51, Name: "Under 10 GB", Specs: []FormatSpec{{Name: "Not over 10 GB", Implementation: SpecSize, Min: 10, Negate: true}}}
	noLimits := func(scores map[int]int) *Context {
		ctx := ctxFor(t, profile("HD-1080p"))
		ctx.Definitions = map[int]QualityDefinition{} // no minimum or maximum for any quality
		ctx.Formats = []CustomFormat{over, under}
		ctx.Profile.FormatScores = scores
		return ctx
	}
	for _, tc := range []struct {
		name    string
		ctx     *Context
		refused bool
		says    string
	}{
		{"no size rule", noLimits(map[int]int{}), false, ""},
		{"a size format scored below zero", noLimits(map[int]int{50: -10000}), true,
			"Size unknown: Harbour gave no size that could be read, so it can't be checked against Size: over 10 GB; you can still grab it by hand from the release list"},
		// "Not over 10 GB" would match a size nobody knows, and reward it.
		{"a negated size format scored above zero", noLimits(map[int]int{51: 100}), true,
			"Size unknown: Harbour gave no size that could be read, so it can't be checked against Under 10 GB; you can still grab it by hand from the release list"},
		{"the factory limits", ctxFor(t, profile("HD-1080p")), true,
			"Size unknown: Harbour gave no size that could be read, so it can't be checked against the size limits for WEBDL-1080p and Big; you can still grab it by hand from the release list"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := one(t, tc.ctx, northlight, cand(title, size(0)))
			if got := d.Has(CodeSizeUnknown); got != tc.refused {
				t.Fatalf("refused for an unknown size: %v, want %v (%v)", got, tc.refused, codes(d))
			}
			if tc.refused && !slices.ContainsFunc(d.Rejections, func(r Rejection) bool { return r.Message == tc.says }) {
				t.Errorf("rejections say %v, want %q", messages(d), tc.says)
			}
			// Neither size format matches a size nobody knows.
			if len(d.Formats) != 0 && tc.ctx.Formats[0].ID == 50 {
				t.Errorf("formats %v matched an unknown size", d.Formats)
			}
		})
	}
	// A size that is known is judged as always.
	if d := one(t, noLimits(map[int]int{50: -10000}), northlight, cand(title, size(6))); d.Has(CodeSizeUnknown) {
		t.Errorf("a 6 GB release: %v", codes(d))
	}
}

// A release refused at 200 GB was taken at size 0 (unknown) as an upgrade
// over a good file: the size format, the limits and the free-space floor
// all skipped it.
func TestAnUnknownSizeDoesntReplaceAFile(t *testing.T) {
	p := profile("Any")
	p.Cutoff = quality.Remux2160p.ID
	ctx := ctxFor(t, p)
	ctx.Profile.FormatScores = map[int]int{9: -10000, 4: -100} // "Big" (over 40 GB), LQ groups
	ctx.FreeSpace = 150 << 30                                  // the floor is 100 GB
	it := northlight
	it.Existing = &ExistingFile{QualityID: quality.Bluray1080p.ID}
	title := "Northlight.2024.2160p.BluRay.x265-GRP"
	if d := one(t, ctx, it, cand(title, size(200))); d.Accepted() {
		t.Fatalf("a 200 GB release accepted: %v", codes(d))
	}
	if d := one(t, ctx, it, cand(title, size(0))); d.Accepted() || !d.Has(CodeSizeUnknown) {
		t.Errorf("the same release of unknown size: accepted %v, %v", d.Accepted(), codes(d))
	}
}

// Music isn't judged by it: an album's size says less, and music has its
// own limits.
func TestAnAlbumOfUnknownSizeIsntRefusedForIt(t *testing.T) {
	ctx := musicCtx(musicProfile(ProfileLossless))
	d := one(t, ctx, glassWeather, cand("The Northern Arc - Glass Weather (2022) [FLAC]", size(0)))
	if d.Has(CodeSizeUnknown) {
		t.Errorf("an album refused for its unknown size: %v", messages(d))
	}
}

// A size misread as a few bytes reaches the engine by any path: RSS matches
// a film by its title, whatever the release's categories, so the indexers'
// guard can't know it is a film. Under 1 MB a film or episode's size is
// unknown here too, so a 41-byte DVDRip doesn't pass a profile whose SD
// qualities have no minimum, with "Big" at -10000.
func TestATinyFilmSizeIsUnknownByAnyPath(t *testing.T) {
	ctx := ctxFor(t, profile("Any"))
	ctx.Profile.FormatScores = map[int]int{9: -10000}
	for _, title := range []string{"Northlight.2024.DVDRip.x264-GRP", "Northlight.2024.480p.WEB-DL.x264-GRP", "Northlight.2024.1080p.BluRay.x264-GRP"} {
		d := one(t, ctx, northlight, cand(title, func(c *Candidate) { c.Size = 41 }))
		if d.Accepted() || !d.Has(CodeSizeUnknown) || d.Candidate.Size != 0 {
			t.Errorf("%s at 41 bytes: accepted %v, size %d, %v", title, d.Accepted(), d.Candidate.Size, messages(d))
		}
	}
	// An album may weigh that little: its size stands.
	if d := one(t, musicCtx(musicProfile(ProfileLossless)), glassWeather, cand("The Northern Arc - Glass Weather (2022) [FLAC]", func(c *Candidate) { c.Size = 41 })); d.Candidate.Size != 41 {
		t.Errorf("an album's 41 bytes became %d", d.Candidate.Size)
	}
}

// Why nothing was grabbed counts a size nobody knows under "size".
func TestReasonCountsAnUnknownSizeUnderSize(t *testing.T) {
	ctx := ctxFor(t, profile("HD-1080p"))
	ctx.Profile.FormatScores = map[int]int{}
	ds := Evaluate(ctx, northlight, []Candidate{
		cand("Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb", size(0)),
		cand("Northlight.2024.1080p.BluRay.x264-GRP", size(0)),
		cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(300)),
	})
	if r := Reason(ds); !strings.Contains(r, "3 turned down for size") {
		t.Errorf("Reason: %q", r)
	}
}

// While the disk fills up a much smaller release goes first; one of unknown
// size isn't taken for the smallest.
func TestAnUnknownSizeIsntPreferredAsTheSmallest(t *testing.T) {
	ctx := ctxFor(t, profile("HD-1080p"))
	ctx.Profile.FormatScores = map[int]int{}
	ctx.Definitions = map[int]QualityDefinition{} // no size rule: the unknown one is accepted
	ctx.Disk = DiskStage{PreferSmaller: true}
	ds := Evaluate(ctx, northlight, []Candidate{
		cand("Northlight.2024.1080p.BluRay.x264-GRP", size(0)),
		cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(8)),
	})
	if best, ok := Best(ds); !ok || best.Candidate.Size == 0 {
		t.Errorf("grabbed %+v while the disk fills up, want the 8 GB release", best.Candidate)
	}
}
