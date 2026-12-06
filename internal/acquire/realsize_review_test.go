package acquire

import (
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Only what the real size brings counts, not a profile edited since.
//
// A release is grabbed at 8 GiB, score 0. The owner then gives a format that
// matches it -10000 (a profile edit). The client reports a size one byte off
// the indexer's. Nothing about the size changed, but judged against the
// grab's own score and formats, the misfit counted as new and Automatic
// removed the download with its data, saying the indexer showed another size.
func TestAProfileEditedSinceIsntCountedAsNew(t *testing.T) {
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 8 << 30}

	then := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	at := decision.Score(then, film, c)
	grabbed := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Languages: []string{"english"}, Score: at.Score, Formats: at.Formats}
	if grabbed.Score != 0 {
		t.Fatalf("score at the grab = %d, want 0", grabbed.Score)
	}

	// The profile as edited since: a format matching the release, at -10000.
	now := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	now.Formats = append(now.Formats, decision.CustomFormat{ID: 99, Name: "No x264",
		Specs: []decision.FormatSpec{{Name: "x264", Implementation: decision.SpecReleaseTitle, Value: `\bx264\b`}}})
	now.Profile.FormatScores[99] = -10000

	real := c.Size + 1 // the client's size, one byte off the indexer's
	if got := atReal(now, film, grabbed, real); len(got) != 0 {
		t.Errorf("a size one byte off, a profile edited since: misfits %+v, want none (the size brought nothing)", got)
	}
}

// A grab by hand over a refusal covers only the size it was taken at,
// a format refusal too: one that came from a size format (HD Space Saver's "Size: over 10 GB" at -10000) is
// cf_score_below_min, the same score and formats at 12 GB and 44.4 GB; a
// 12 GB grab by hand that is really 44.4 GB was neither stopped nor held.
func TestASizeFormatRefusalTakenAt12GBDoesntCover44GB(t *testing.T) {
	ctx := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 12_000_000_000}
	at := decision.Score(ctx, film, c)
	grabbed := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Languages: []string{"english"}, Score: at.Score, Formats: at.Formats,
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin, Permanent: true}}}
	if grabbed.Score != -10000 {
		t.Fatalf("score at the grab = %d, want -10000", grabbed.Score)
	}
	if got := atReal(ctx, film, grabbed, 44_400_000_000); len(got) == 0 {
		t.Errorf("taken by hand at 12 GB over the size format, really 44.4 GB: no misfit, want it stopped (3.7 times what was taken)")
	}
	big := c
	big.Size = 44_400_000_000
	now := decision.Score(ctx, film, big)
	if kept := stillTaken(grabbed, big.Size, now.Score, now.Formats); len(kept) != 0 {
		t.Errorf("the 12 GB refusal is kept with the release at 44.4 GB: %+v", kept)
	}
}
