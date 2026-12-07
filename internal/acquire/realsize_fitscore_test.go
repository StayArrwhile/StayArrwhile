package acquire

import (
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// A file just past a size format's bound is kept as fitting (FitMargin),
// and is scored so: the score kept with the download (and then the file)
// is the one at the kindest size within the margin, as the fit verdict
// takes it. Scored at its exact size, its cutoff counted as unmet, and the
// release it came from was grabbed again as an upgrade over itself, and
// again after each import. HD Space Saver ("Size: over 10 GB" at -10000):
// a release shown at 9.9 GiB that is 10.3 GiB.
func TestAFileJustPastASizeBoundIsntGrabbedAgain(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC)
	film := decision.Item{Kind: "film", ID: 1, Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	c := decision.Candidate{GUID: "g", Title: "Northlight.2024.1080p.BluRay.x264-GRP", Size: 99 * (1 << 30) / 10,
		Indexer: "Harbour", IndexerID: 1, Protocol: decision.Usenet, PublishDate: now.Add(-48 * time.Hour)}
	ctx := sizeCtx(t, decision.ProfileHDSpaceSaver, decision.DefaultDefinitions())
	ctx.Now, ctx.Search = now, "auto"
	ctx.DelayProfiles = []decision.DelayProfile{decision.DefaultDelayProfile()}
	first := decision.Evaluate(ctx, film, []decision.Candidate{c})[0]
	if !first.Accepted() || first.Score != 0 {
		t.Fatalf("first grab: accepted %v score %d %+v", first.Accepted(), first.Score, first.Rejections)
	}
	real := int64(103 * (1 << 30) / 10)
	ms, stored, fits := judge(ctx, film, first, real)
	t.Logf("size check at 10.3 GiB: misfits %v, fits %v, score kept with the download %d, formats %v", ms, fits, stored.Score, stored.Formats)
	if len(ms) != 0 || !fits {
		t.Fatalf("the size check holds it: %+v", ms)
	}
	if stored.Score != 0 {
		t.Errorf("the score kept with the download is %d, under the cutoff, though it fits: want 0, as the fit check takes it", stored.Score)
	}
	_, fscore := decision.CheckFitScore(ctx, film, decision.FileFacts{Title: c.Title, QualityID: quality.Bluray1080p.ID, Size: real, Languages: []string{"english"}})
	if fscore != stored.Score {
		t.Errorf("the library scores the file %d, the size check kept %d: one score for the one size", fscore, stored.Score)
	}
	have := film
	have.Existing = &decision.ExistingFile{QualityID: quality.Bluray1080p.ID, CFScore: stored.Score, Size: real,
		Revision: quality.Revision{Version: 1}, ReleaseGroup: "GRP", Languages: []string{"english"}}
	if !decision.CutoffMet(ctx.Profile, have.Existing) {
		t.Errorf("the file's cutoff isn't met (score %d): the upgrade search looks for it again", stored.Score)
	}
	if again := decision.Evaluate(ctx, have, []decision.Candidate{c})[0]; again.Accepted() {
		t.Errorf("the release the file came from is taken again as an upgrade over itself (file %d, release %d)", have.Existing.CFScore, again.Score)
	}
}
