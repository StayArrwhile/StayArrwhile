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

// TestAProfileEditedSinceIsntCountedAsNewWhateverTheSize: upgrade day with
// a real size more than 5% over the indexer's (8.0 GiB shown, 8.6 GiB real:
// a page that rounds, or says GB for GiB). The profile's edit refuses the
// release at either size alike (same score, same formats, under the limit),
// so it isn't the size check's to act on; it was, treated as a refusal taken
// at the grabbed size, and the 5% bound then removed it with its data.
func TestAProfileEditedSinceIsntCountedAsNewWhateverTheSize(t *testing.T) {
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 8 << 30}

	then := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	at := decision.Score(then, film, c)
	grabbed := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Languages: []string{"english"}, Score: at.Score, Formats: at.Formats}
	if grabbed.Score != 0 {
		t.Fatalf("score at the grab = %d, want 0", grabbed.Score)
	}

	now := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	now.Formats = append(now.Formats, decision.CustomFormat{ID: 99, Name: "Upscaled",
		Specs: []decision.FormatSpec{{Name: "x264", Implementation: decision.SpecReleaseTitle, Value: `\bx264\b`}}})
	now.Profile.FormatScores[99] = -10000

	for _, real := range []int64{c.Size + 1, c.Size * 104 / 100, c.Size * 106 / 100, 9_234_000_000} {
		a, b := decision.Score(now, film, c), decision.Score(now, film, decision.Candidate{Title: c.Title, Size: real})
		if a.Score != b.Score || len(a.Formats) != len(b.Formats) {
			t.Fatalf("the size changes the score: %d at the grab's size, %d at %d", a.Score, b.Score, real)
		}
		if got := atReal(now, film, grabbed, real); len(got) != 0 {
			t.Errorf("real size %d (%.1f%% over the page's), a profile edited since, the same score and formats at both sizes: misfits %+v, want none",
				real, 100*float64(real-c.Size)/float64(c.Size), got)
		}
	}
}

// TestASecondSizeThatStillDoesntFitIsntFitting: a download judged at
// 44.4 GB is refused and asked about, and its release is kept at 44.4 GB.
// The client then reports 43 GB (a file deselected), still refused. Judged
// again it brings no new misfit; that read as "it fits now", and the card
// was closed and the download started.
func TestASecondSizeThatStillDoesntFitIsntFitting(t *testing.T) {
	ctx := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 8 << 30}
	at := decision.Score(ctx, film, c)
	grabbed := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Languages: []string{"english"}, Score: at.Score, Formats: at.Formats}

	const first, second = 44_400_000_000, 43_000_000_000
	if got := atReal(ctx, film, grabbed, first); len(got) == 0 {
		t.Fatalf("at 44.4 GB: no misfit")
	}
	// As AtRealSize stores it with the download after the first judgement.
	_, stored, fits := judge(ctx, film, grabbed, first)
	if fits {
		t.Fatalf("44.4 GB fits")
	}
	if len(stored.Rejections) != 0 {
		t.Fatalf("stored with refusals the owner never took: %+v", stored.Rejections)
	}
	// The whole truth at the second size: the profile still refuses it.
	if ms := decision.CheckFit(ctx, film, decision.FileFacts{Title: c.Title, QualityID: quality.Bluray1080p.ID, Size: second, Languages: []string{"english"}}); len(ms) == 0 {
		t.Fatalf("43 GB fits HD Space Saver?")
	}
	if _, _, fits := judge(ctx, film, stored, second); fits {
		t.Errorf("asked about at 44.4 GB, now 43 GB and still refused by the profile: read as fitting (the card closed, the download started)")
	}
	if _, _, fits := judge(ctx, film, stored, 9_000_000_000); !fits {
		t.Errorf("at 9 GB it fits HD Space Saver")
	}
}

// TestARefusalTakenByHandDoesntCoverAFormatAddedSince: a release taken by
// hand over a "-100 for x264" format; the profile then gains a format that
// matches it at -10000 (upgrade day's "Upscaled"); the client's size is one
// byte off. Measured against today's profile, the refusal "still held" and
// was kept with today's score and formats, so the import guard read the new
// format as one the owner took, and the file went in unasked.
func TestARefusalTakenByHandDoesntCoverAFormatAddedSince(t *testing.T) {
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 8 << 30}
	x264 := decision.CustomFormat{ID: 98, Name: "No x264",
		Specs: []decision.FormatSpec{{Name: "x264", Implementation: decision.SpecReleaseTitle, Value: `\bx264\b`}}}
	then := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	then.Formats = append(then.Formats, x264)
	then.Profile.FormatScores[98] = -100
	at := decision.Score(then, film, c)
	grabbed := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Languages: []string{"english"}, Score: at.Score, Formats: at.Formats,
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin, Permanent: true}}}
	if grabbed.Score != -100 {
		t.Fatalf("score at the grab = %d, want -100", grabbed.Score)
	}
	now := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	now.Formats = append(now.Formats, x264, decision.CustomFormat{ID: 99, Name: "Upscaled",
		Specs: []decision.FormatSpec{{Name: "grp", Implementation: decision.SpecReleaseTitle, Value: `-GRP\b`}}})
	now.Profile.FormatScores[98], now.Profile.FormatScores[99] = -100, -10000

	real := c.Size + 1
	misfits, stored, _ := judge(now, film, grabbed, real)
	if len(misfits) != 0 {
		t.Errorf("a size one byte off, the profile edited since: misfits %+v, want none (the size brought nothing)", misfits)
	}

	f := decision.FileFacts{Title: c.Title, QualityID: quality.Bluray1080p.ID, Size: real, Languages: []string{"english"}}
	formats, score, _ := decision.FileScore(now, film, f)
	// Never judged by the size check: the import goes by the grab as it was.
	if decision.OwnerAccepted(grabbed, decision.Misfit{Code: decision.CodeScoreBelowMin}, real, score, formats) {
		t.Fatalf("the grab as taken (-100) covers the file at %d", score)
	}
	if decision.OwnerAccepted(stored, decision.Misfit{Code: decision.CodeScoreBelowMin}, real, score, formats) {
		t.Errorf("taken by hand at -100 over x264; after the size check the stored release is score %d with %d formats and refusals %+v: "+
			"the import takes the file (score %d, \"Upscaled\" at -10000) as chosen, unasked", stored.Score, len(stored.Formats), stored.Rejections, score)
	}
}

// TestAQualityRefusalTakenByHandIsntBoundBySize: a release taken by hand
// over a refusal that has nothing to do with size, its quality (2160p under
// HD Space Saver). The page showed 8.0 GiB, the client reports 8.6 GiB (7.5%
// over). No size makes a quality refusal more or less; it counted as a
// refusal taken at a smaller size, and Automatic removed the download.
func TestAQualityRefusalTakenByHandIsntBoundBySize(t *testing.T) {
	ctx := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.2160p.WEB-DL.x265-GRP", Size: 8 << 30}
	grabbed := decision.Score(ctx, film, c) // as a grab by hand keeps it: with its refusals
	t.Logf("as grabbed: quality %s, score %d, refusals %+v", grabbed.Quality.Name, grabbed.Score, grabbed.Rejections)
	if !grabbed.Has(decision.CodeQualityNotAllowed) {
		t.Fatalf("not refused for its quality: %+v", grabbed.Rejections)
	}
	for _, real := range []int64{c.Size + 1, c.Size * 104 / 100, 9_234_000_000} {
		ms, stored, fits := judge(ctx, film, grabbed, real)
		f := decision.FileFacts{Title: c.Title, QualityID: grabbed.Quality.ID, Size: real, Languages: grabbed.Languages}
		formats, score, _ := decision.FileScore(ctx, film, f)
		importTakes := true
		for _, m := range decision.CheckFit(ctx, film, f) {
			importTakes = importTakes && decision.OwnerAccepted(stored, m, real, score, formats)
		}
		if len(ms) != 0 {
			t.Errorf("real size %d (%.1f%% over the page's), taken by hand over its quality: misfits %+v (Automatic removes it with its data); fits %v; the import would take it: %v",
				real, 100*float64(real-c.Size)/float64(c.Size), ms, fits, importTakes)
		}
	}
}

// TestASizeFormatBoundStraddledWithinTheMargin: the fit check scores at the
// kindest size within 5% (a size format counts only when it holds whichever
// way the size was rounded); worse() compared exact-size scores. A release
// shown at 9.9 GiB that is 10.3 GiB (4% over; HD Space Saver's "over
// 10 GB" isn't held against it by the fit check), with a profile edited
// since the grab: the profile refuses it at either size alike.
func TestASizeFormatBoundStraddledWithinTheMargin(t *testing.T) {
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 99 * (1 << 30) / 10}
	then := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	at := decision.Score(then, film, c)
	grabbed := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Languages: []string{"english"}, Score: at.Score, Formats: at.Formats}
	if grabbed.Score != 0 {
		t.Fatalf("score at the grab %d", grabbed.Score)
	}
	real := int64(103 * (1 << 30) / 10)
	// Without the edit: the size brings nothing (within the margin).
	if ms := atReal(then, film, grabbed, real); len(ms) != 0 {
		t.Fatalf("no edit, 4%% over: %+v", ms)
	}
	now := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	now.Formats = append(now.Formats, decision.CustomFormat{ID: 99, Name: "Upscaled",
		Specs: []decision.FormatSpec{{Name: "x264", Implementation: decision.SpecReleaseTitle, Value: `\bx264\b`}}})
	now.Profile.FormatScores[99] = -10000
	a := decision.CheckFit(now, film, decision.FileFacts{Title: c.Title, QualityID: quality.Bluray1080p.ID, Size: c.Size, Languages: []string{"english"}})
	b := decision.CheckFit(now, film, decision.FileFacts{Title: c.Title, QualityID: quality.Bluray1080p.ID, Size: real, Languages: []string{"english"}})
	t.Logf("fit check at the page's size: %+v", a)
	t.Logf("fit check at the real size:   %+v", b)
	if ms := atReal(now, film, grabbed, real); len(ms) != 0 {
		t.Errorf("a profile edited since, a size 4%% over the page's, the same fit-check words at both sizes: misfits %+v (Automatic removes it)", ms)
	}
}

// TestARefusalTakenByHandIsKeptAcrossASizeFormatWithinTheMargin: what the
// stored release keeps of the refusals the owner took is judged at the
// kindest size within 5%, as worse() and the fit check are. Taken by hand
// over a "-100 for x264" format at 9.9 GiB; really 10.3 GiB (4% over,
// across HD Space Saver's "over 10 GB" bound): it was dropped.
func TestARefusalTakenByHandIsKeptAcrossASizeFormatWithinTheMargin(t *testing.T) {
	ctx := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	ctx.Formats = append(ctx.Formats, decision.CustomFormat{ID: 99, Name: "No x264",
		Specs: []decision.FormatSpec{{Name: "x264", Implementation: decision.SpecReleaseTitle, Value: `\bx264\b`}}})
	ctx.Profile.FormatScores[99] = -100
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 99 * (1 << 30) / 10}
	grabbed := decision.Score(ctx, film, c)
	t.Logf("as grabbed: score %d, refusals %+v", grabbed.Score, grabbed.Rejections)
	if !grabbed.Has(decision.CodeScoreBelowMin) {
		t.Fatalf("not refused for its score")
	}
	real := int64(103 * (1 << 30) / 10)
	ms, stored, fits := judge(ctx, film, grabbed, real)
	t.Logf("judged at 10.3 GiB: misfits %+v, fits %v, stored score %d, stored refusals %+v", ms, fits, stored.Score, stored.Rejections)
	if len(ms) != 0 {
		t.Errorf("4%% over: misfits %+v", ms)
	}
	if !stored.Has(decision.CodeScoreBelowMin) {
		t.Errorf("the refusal the owner took is dropped from the stored release at a size within the margin (TakenByHand is lost; the import holds it): %+v", stored.Rejections)
	}
}

// TestTheSizeCheckReadsTheReleasesFlags: the engine and the import guard
// score a release with its indexer flags; the size check's fit check
// didn't. A profile with a mild size penalty and a bigger freeleech bonus:
// the engine takes the release at its real size too (the bonus outweighs
// the penalty), and the size check refused it, so Automatic would have
// removed it.
func TestTheSizeCheckReadsTheReleasesFlags(t *testing.T) {
	ctx := sizeCtx(t, decision.ProfileHD1080p, decision.DefaultDefinitions())
	ctx.Formats = append(ctx.Formats,
		decision.CustomFormat{ID: 901, Name: "Big", Specs: []decision.FormatSpec{{Name: "over 10 GB", Implementation: decision.SpecSize, Min: 10}}},
		decision.CustomFormat{ID: 902, Name: "Freeleech", Specs: []decision.FormatSpec{{Name: "freeleech", Implementation: decision.SpecIndexerFlag, Value: "1"}}})
	ctx.Profile.FormatScores[901] = -10
	ctx.Profile.FormatScores[902] = 100
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 8 << 30, IndexerFlags: decision.FlagFreeleech}
	at := decision.Score(ctx, film, c)
	real := c
	real.Size = 12 << 30
	now := decision.Score(ctx, film, real)
	t.Logf("profile minimum %d; engine at the page's size: score %d, rejections %v; at the real size: score %d, rejections %v",
		ctx.Profile.MinFormatScore, at.Score, at.Rejections, now.Score, now.Rejections)
	if len(at.Rejections) != 0 || len(now.Rejections) != 0 {
		t.Fatalf("setup: the engine itself turns it down")
	}
	grabbed := decision.Decision{Candidate: c, Quality: quality.Bluray1080p, Languages: []string{"english"}, Score: at.Score, Formats: at.Formats}
	misfits, release, fits := judge(ctx, film, grabbed, real.Size)
	t.Logf("size check: misfits %+v, kept score %d, fits %v", misfits, release.Score, fits)
	if len(misfits) != 0 {
		t.Errorf("the engine takes the release at its real size (score %d, minimum %d), the size check refuses it: %+v", now.Score, ctx.Profile.MinFormatScore, misfits)
	}
}
