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
