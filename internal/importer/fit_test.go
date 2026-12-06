package importer

import (
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// spaceSaver is a new install's HD Space Saver: "Size: over 10 GB" at
// -10000, a minimum score of 0, the default film size limits.
func spaceSaver(t *testing.T) *decision.Context {
	t.Helper()
	profiles, scores := decision.DefaultProfiles()
	fmts := decision.DefaultVideoFormats()
	ids := map[string]int{}
	for i := range fmts {
		fmts[i].ID = i + 1
		ids[fmts[i].Name] = fmts[i].ID
	}
	ctx := &decision.Context{Formats: fmts, Definitions: map[int]decision.QualityDefinition{}, Settings: decision.DefaultSettings(), FreeSpace: -1}
	for _, d := range decision.DefaultDefinitions() {
		ctx.Definitions[d.QualityID] = d
	}
	for _, p := range profiles {
		if p.Name == decision.ProfileHDSpaceSaver {
			ctx.Profile = p
		}
	}
	ctx.Profile.FormatScores = map[int]int{}
	for f, s := range scores[decision.ProfileHDSpaceSaver] {
		ctx.Profile.FormatScores[ids[f]] = s
	}
	return ctx
}

// TestTheGuardTakesWhatTheOwnerTookAtThatSizeAndScore: a file the owner took
// knowingly goes in (a grab by hand over the same refusal, or "Keep
// downloading" at its real size), but only at no bigger a size (give or
// take 5%) and no lower a score than they took it at. A grab by hand over a
// 50 GB size refusal that turns out 60 GB is held all the same.
func TestTheGuardTakesWhatTheOwnerTookAtThatSizeAndScore(t *testing.T) {
	ctx := spaceSaver(t)
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	const title = "Northlight.2024.1080p.BluRay.x264-GRP"
	// took is the release as the owner took it at size: its formats at that
	// size, the score given, the refusals they went over.
	took := func(size int64, score int, codes ...string) decision.Decision {
		c := decision.Candidate{Title: title, Size: size}
		d := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Score: score, Formats: decision.Score(ctx, film, c).Formats}
		for _, c := range codes {
			d.Rejections = append(d.Rejections, decision.Rejection{Code: c, Message: "Kept by you at its real size: …", Permanent: true})
		}
		return d
	}
	file := func(size int64) decision.FileFacts {
		return decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: size, Languages: []string{"english"}}
	}
	for _, c := range []struct {
		name    string
		grabbed decision.Decision
		size    int64
		force   bool
		held    bool
	}{
		{"nothing taken knowingly", took(8<<30, 0), 44_400_000_000, false, true},
		{"kept at its real size", took(44_400_000_000, -10000, decision.CodeScoreBelowMin), 44_400_000_000, false, false},
		{"kept, and scoring lower than then", took(44_400_000_000, -5000, decision.CodeScoreBelowMin), 44_400_000_000, false, true},
		{"grabbed by hand over a 50 GB size refusal, and 50 GB", took(50_000_000_000, -10000, decision.CodeSizeTooLarge, decision.CodeScoreBelowMin),
			51_000_000_000, false, false},
		{"grabbed by hand over a 50 GB size refusal, and 60 GB", took(50_000_000_000, -10000, decision.CodeSizeTooLarge, decision.CodeScoreBelowMin),
			60_000_000_000, false, true},
		{"kept at 44.4 GB, and over the limit too", took(44_400_000_000, -10000, decision.CodeScoreBelowMin), 60_000_000_000, false, true},
		{"Import anyway", took(8<<30, 0), 60_000_000_000, true, false},
	} {
		keep, held := fitVerdict(ctx, film, file(c.size), c.grabbed, Options{Force: c.force})
		if held != c.held || len(keep) == 0 {
			t.Errorf("%s: held %v (misfits %v), want held %v", c.name, held, keep, c.held)
		}
	}
}

// TestTakingOneFormatIsntTakingAnother: every custom format refusal has the
// one code, so a release grabbed by hand over one format scored down ("LQ"
// here) is taken over that format only. A copy that also turns out to match
// "Size: over 10 GB" is held, whatever its score says next to the one taken.
func TestTakingOneFormatIsntTakingAnother(t *testing.T) {
	ctx := spaceSaver(t)
	ctx.Formats = append(ctx.Formats, decision.CustomFormat{ID: 50, Name: "LQ",
		Specs: []decision.FormatSpec{{Name: "LQ", Implementation: decision.SpecReleaseTitle, Value: `-GRP\b`}}})
	ctx.Profile.FormatScores[50] = -100
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	const title = "Northlight.2024.1080p.BluRay.x264-GRP"
	// Taken at a score far below what the copy scores, so only the formats
	// can tell.
	grabbed := decision.Decision{Candidate: decision.Candidate{Title: title, Size: 8 << 30}, Quality: quality.Bluray1080p, Score: -20000,
		Formats:    []decision.FormatMatch{{ID: 50, Name: "LQ", Score: -100}},
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin, Permanent: true}}}
	for _, c := range []struct {
		name string
		size int64
		held bool
	}{
		{"only the format taken", 8 << 30, false},
		{"over 10 GB as well", 44_400_000_000, true},
	} {
		f := decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: c.size, Languages: []string{"english"}}
		keep, held := fitVerdict(ctx, film, f, grabbed, Options{})
		if held != c.held || len(keep) == 0 {
			t.Errorf("%s: held %v (misfits %v), want held %v", c.name, held, keep, c.held)
		}
	}
}

// TestTheGuardHoldsA44GBFileOnA12GBGrabByHand: a refusal that came from a
// size format is cf_score_below_min, with the same score and formats at
// 12 GB and 44.4 GB ("Size: over 10 GB", -10000); taken by hand at 12 GB, a
// 44.4 GB file is more than the owner took.
func TestTheGuardHoldsA44GBFileOnA12GBGrabByHand(t *testing.T) {
	ctx := spaceSaver(t)
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	const title = "Northlight.2024.1080p.BluRay.x264-GRP"
	c := decision.Candidate{Title: title, Size: 12_000_000_000}
	at := decision.Score(ctx, film, c) // as the engine judged it at the grab
	if at.Score != -10000 || len(at.Formats) == 0 {
		t.Fatalf("at the grab: score %d, formats %+v", at.Score, at.Formats)
	}
	grabbed := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Score: at.Score, Formats: at.Formats,
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin, Message: "Custom format score -10000 is below the profile minimum of 0", Permanent: true}}}
	f := decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: 44_400_000_000, Languages: []string{"english"}}
	keep, held := fitVerdict(ctx, film, f, grabbed, Options{})
	if !held {
		t.Errorf("grabbed by hand at 12 GB over the size format, the file is 44.4 GB: not held (misfits %+v), want held", keep)
	}
}
