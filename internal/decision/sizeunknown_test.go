package decision

import (
	"slices"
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
			"Size unknown: Harbour gave no size that could be read, so it can't be checked against Size: over 10 GB"},
		// "Not over 10 GB" would match a size nobody knows, and reward it.
		{"a negated size format scored above zero", noLimits(map[int]int{51: 100}), true,
			"Size unknown: Harbour gave no size that could be read, so it can't be checked against Under 10 GB"},
		{"the factory limits", ctxFor(t, profile("HD-1080p")), true,
			"Size unknown: Harbour gave no size that could be read, so it can't be checked against the size limits for WEBDL-1080p and Big"},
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
// all skipped it (grab audit H1).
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
