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
		keep, held := fitVerdict(ctx, film, file(c.size), c.grabbed, Options{Force: c.force}, 0)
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
		keep, held := fitVerdict(ctx, film, f, grabbed, Options{}, 0)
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
	keep, held := fitVerdict(ctx, film, f, grabbed, Options{}, 0)
	if !held {
		t.Errorf("grabbed by hand at 12 GB over the size format, the file is 44.4 GB: not held (misfits %+v), want held", keep)
	}
}

// TestTheGuardHoldsAPackBiggerThanTaken: a pack taken by hand at 60 GiB for
// six episodes (10 GiB each, over the limit) whose files are 20 GiB each
// (120 GiB all told) went in: each file was compared with the whole pack's
// size taken. The pack's size all told is compared with it now.
func TestTheGuardHoldsAPackBiggerThanTaken(t *testing.T) {
	profiles, scores := decision.DefaultProfiles()
	fmts := decision.DefaultVideoFormats()
	ids := map[string]int{}
	for i := range fmts {
		fmts[i].ID = i + 1
		ids[fmts[i].Name] = fmts[i].ID
	}
	ctx := &decision.Context{Formats: fmts, Definitions: map[int]decision.QualityDefinition{}, Settings: decision.DefaultSettings(), FreeSpace: -1}
	for _, d := range decision.DefaultTVDefinitions() {
		ctx.Definitions[d.QualityID] = d
	}
	for _, p := range profiles {
		if p.Name == decision.ProfileAny {
			ctx.Profile = p
		}
	}
	ctx.Profile.FormatScores = map[int]int{}
	for f, s := range scores[decision.ProfileAny] {
		ctx.Profile.FormatScores[ids[f]] = s
	}
	const gib = 1 << 30
	const title = "Undertow.S01.1080p.BluRay.x264-GRP"
	// One episode of the pack, as the series import builds its item.
	ep := decision.Item{Kind: "episode", RuntimeMin: 52, OriginalLanguage: "english", EpisodeIDs: []int64{701}}
	grabbed := decision.Decision{Candidate: decision.Candidate{Title: title, Size: 60 * gib}, Quality: quality.Bluray1080p,
		EpisodeIDs: []int64{701, 702, 703, 704, 705, 706},
		Rejections: []decision.Rejection{{Code: decision.CodeSizeTooLarge, Message: "Too large", Permanent: true}}}
	// As taken: 10 GiB an episode. It goes in, as chosen.
	if _, held := fitVerdict(ctx, ep, decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: 10 * gib, Languages: []string{"english"}}, grabbed, Options{}, 60*gib); held {
		t.Fatalf("an episode file at the size taken was held")
	}
	// Twice what was taken: 20 GiB an episode (the pack is 120 GiB, not 60).
	keep, held := fitVerdict(ctx, ep, decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: 20 * gib, Languages: []string{"english"}}, grabbed, Options{}, 120*gib)
	if !held {
		t.Errorf("a pack taken at 60 GiB (10 GiB an episode) whose files are 20 GiB each: not held (misfits %+v), want held", keep)
	}
}

// TestTheGuardScoresAFileWithItsReleasesFlags: a release kept at its real
// size with a format for an indexer flag (freeleech, +500) scores without
// it as a bare file; scored so, the file read as lower than kept and was
// held again at the import.
func TestTheGuardScoresAFileWithItsReleasesFlags(t *testing.T) {
	ctx := spaceSaver(t)
	ctx.Formats = append(ctx.Formats, decision.CustomFormat{ID: 60, Name: "Freeleech",
		Specs: []decision.FormatSpec{{Name: "Freeleech", Implementation: decision.SpecIndexerFlag, Value: "1"}}})
	ctx.Profile.FormatScores[60] = 500
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	const title = "Northlight.2024.1080p.BluRay.x264-GRP"
	c := decision.Candidate{Title: title, Size: 44_400_000_000, IndexerFlags: 1}
	at := decision.Score(ctx, film, c) // as kept: -10000 + 500
	kept := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Score: at.Score, Formats: at.Formats,
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin, Message: "Kept by you at its real size: …", Permanent: true}}}
	f := decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: 44_400_000_000, Languages: []string{"english"}}
	if keep, held := fitVerdict(ctx, film, f, kept, Options{}, 0); held {
		t.Errorf("kept at %d with its freeleech format, the file is held: %+v", at.Score, keep)
	}
}

// tvAny is a new install's Any profile with the series size limits.
func tvAny() *decision.Context {
	profiles, scores := decision.DefaultProfiles()
	fmts := decision.DefaultVideoFormats()
	ids := map[string]int{}
	for i := range fmts {
		fmts[i].ID = i + 1
		ids[fmts[i].Name] = fmts[i].ID
	}
	ctx := &decision.Context{Formats: fmts, Definitions: map[int]decision.QualityDefinition{}, Settings: decision.DefaultSettings(), FreeSpace: -1}
	for _, d := range decision.DefaultTVDefinitions() {
		ctx.Definitions[d.QualityID] = d
	}
	for _, p := range profiles {
		if p.Name == decision.ProfileAny {
			ctx.Profile = p
		}
	}
	ctx.Profile.FormatScores = map[int]int{}
	for f, s := range scores[decision.ProfileAny] {
		ctx.Profile.FormatScores[ids[f]] = s
	}
	return ctx
}

// TestAnHonestPackWithUnevenEpisodesGoesIn: a pack exactly as big as it
// was taken, whose episodes aren't all one size (they never are): taken by
// hand at 60 GiB for six episodes over the size limit, five files of
// 9.6 GiB and a double-length opener of 12 GiB, 60 GiB in all. Held each
// to an even share, the opener was held, though the pack is byte for byte
// what the owner took.
func TestAnHonestPackWithUnevenEpisodesGoesIn(t *testing.T) {
	ctx := tvAny()
	const gib = 1 << 30
	const title = "Undertow.S01.1080p.BluRay.x264-GRP"
	grabbed := decision.Decision{Candidate: decision.Candidate{Title: title, Size: 60 * gib}, Quality: quality.Bluray1080p,
		EpisodeIDs: []int64{701, 702, 703, 704, 705, 706},
		Rejections: []decision.Rejection{{Code: decision.CodeSizeTooLarge, Message: "Too large", Permanent: true}}}
	sizes := []int64{12 * gib, 96 * gib / 10, 96 * gib / 10, 96 * gib / 10, 96 * gib / 10, 96 * gib / 10}
	var total int64
	for i, size := range sizes {
		total += size
		ep := decision.Item{Kind: "episode", RuntimeMin: 52, OriginalLanguage: "english", EpisodeIDs: []int64{701 + int64(i)}}
		keep, held := fitVerdict(ctx, ep, decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: size, Languages: []string{"english"}}, grabbed, Options{}, 60*gib)
		if held {
			t.Errorf("episode %d, %.1f GiB of a pack that is the 60 GiB it was taken at: held (%+v)", i+1, float64(size)/gib, keep)
		}
	}
	if total > 60*gib {
		t.Fatalf("the pack is %d, more than taken", total)
	}
}

// TestAnHonestPackTakenOverAFormatGoesIn: the same for a format refusal
// that has nothing to do with size: a pack taken by hand over a "-100 for
// x264" format, 12 GiB for six episodes, well inside the size limits. Its
// files are 2.4 GiB and five of 1.92 GiB, 12 GiB in all; the 2.4 GiB one
// was held.
func TestAnHonestPackTakenOverAFormatGoesIn(t *testing.T) {
	ctx := tvAny()
	ctx.Formats = append(ctx.Formats, decision.CustomFormat{ID: 990, Name: "No x264",
		Specs: []decision.FormatSpec{{Name: "x264", Implementation: decision.SpecReleaseTitle, Value: `\bx264\b`}}})
	ctx.Profile.FormatScores[990] = -100
	const gib = 1 << 30
	const title = "Undertow.S01.1080p.BluRay.x264-GRP"
	item := decision.Item{Kind: "episode", RuntimeMin: 52 * 6, OriginalLanguage: "english", EpisodeIDs: []int64{701, 702, 703, 704, 705, 706}}
	at := decision.Score(ctx, item, decision.Candidate{Title: title, Size: 12 * gib})
	grabbed := decision.Decision{Candidate: decision.Candidate{Title: title, Size: 12 * gib}, Quality: quality.Bluray1080p,
		EpisodeIDs: item.EpisodeIDs, Score: at.Score, Formats: at.Formats,
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin, Message: "Custom format score is below the profile minimum", Permanent: true}}}
	for i, size := range []int64{24 * gib / 10, 192 * gib / 100, 192 * gib / 100} {
		ep := decision.Item{Kind: "episode", RuntimeMin: 52, OriginalLanguage: "english", EpisodeIDs: []int64{701 + int64(i)}}
		f := decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: size, Languages: []string{"english"}}
		ms := decision.CheckFit(ctx, ep, f)
		for _, m := range ms {
			if m.Code != decision.CodeScoreBelowMin {
				t.Fatalf("score at the grab %d; the file's misfits = %+v, want the format refusal alone", at.Score, ms)
			}
		}
		if len(ms) == 0 {
			t.Fatalf("the file fits")
		}
		if keep, held := fitVerdict(ctx, ep, f, grabbed, Options{}, 12*gib); held {
			t.Errorf("episode %d, %.2f GiB of a 12 GiB pack taken over a format that isn't about size: held (%+v)", i+1, float64(size)/gib, keep)
		}
	}
}
