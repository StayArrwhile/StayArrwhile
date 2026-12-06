package decision

// The fit check against what a sign-off review found it got wrong: each
// test failed before its fix.

import (
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

func probeCtx(p Profile, fmts []CustomFormat) *Context {
	return &Context{Now: now, Profile: p, Definitions: defs(), Formats: fmts,
		DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
}

func probeHD() Profile {
	return Profile{Name: "HD-1080p", UpgradeAllowed: true, Cutoff: quality.Bluray1080p.ID, Language: "any",
		Items: Allow(DefaultLadder(), GroupWEB1080p, quality.Bluray1080p.ID), FormatScores: map[int]int{}}
}

// A negative format that matches on what a name LACKS (TRaSH's
// "No-RlsGroup", a negated release-title condition) flags every renamed
// library file, though nothing about the file is wrong.
func TestFitIgnoresAFormatMatchingOnlyOnWhatTheNameLacks(t *testing.T) {
	p := probeHD()
	fmts := []CustomFormat{{ID: 1, Name: "No-RlsGroup", Specs: []FormatSpec{
		{Name: "No -RlsGroup", Implementation: SpecReleaseTitle, Value: `-[a-z0-9]+$`, Negate: true, Required: true}}}}
	p.FormatScores[1] = -10000
	ctx := probeCtx(p, fmts)
	// As found.go and the *arr importer store a renamed file: its own name.
	ms := CheckFit(ctx, northlight, FileFacts{Title: "Northlight (2024) [Bluray-1080p]", QualityID: quality.Bluray1080p.ID, Size: 9 << 30})
	if len(ms) != 0 {
		t.Fatalf("a renamed 9 GiB Bluray-1080p file is flagged for the group its name lost: %+v", ms)
	}
}

// Found on disk gives "Northlight (2024).mkv" the quality its extension
// guesses (WEBDL-720p), and the fit check then holds a 60 GiB remux to
// WEBDL-720p's size limit.
func TestFitDoesntHoldAFileToAQualityItsExtensionGuessed(t *testing.T) {
	q := parser.FileQuality(parser.ParseQuality("Northlight (2024).mkv"))
	if !q.FromExtension {
		t.Skipf("the name's quality isn't from the extension: %+v", q)
	}
	ctx := probeCtx(probeHD(), nil)
	ms := CheckFit(ctx, northlight, FileFacts{Title: "Northlight (2024)", QualityID: q.Quality.ID, Size: 60 << 30})
	for _, m := range ms {
		if m.Code == CodeSizeTooLarge {
			t.Fatalf("an untagged file (quality %s, guessed from .mkv) is flagged by that quality's size limit: %s", q.Quality.Name, m.Text)
		}
	}
}

// The import guard reads the file with the name's languages only
// (importer.go: FileFacts{Languages: parsed.Languages}); the grab also had
// the indexer's. A release the engine accepted on the indexer's word is
// then held at import by a language format.
func TestFitJudgesTheLanguagesTheGrabHad(t *testing.T) {
	p := probeHD()
	fmts := []CustomFormat{{ID: 1, Name: "Language: Not English", Specs: []FormatSpec{
		{Name: "Not English", Implementation: SpecLanguage, Value: "1", Negate: true, Required: true}}}}
	p.FormatScores[1] = -10000
	ctx := probeCtx(p, fmts)
	item := northlight
	item.OriginalLanguage = "japanese"
	title := "Northlight.2024.1080p.BluRay.x264-GRP"
	c := Candidate{GUID: title, Title: title, Indexer: "Harbour", IndexerID: 1, Protocol: Usenet, Size: 9 << 30,
		PublishDate: now.Add(-48 * time.Hour), Languages: []string{"english", "japanese"}}
	d := Score(ctx, item, c)
	if d.Has(CodeScoreBelowMin) {
		t.Skipf("the grab itself refuses it: %v", codes(d))
	}
	// What the import passes: the release title, and the languages its name
	// and the indexer gave, as the grab had them.
	parsed := parser.ParseFilm(title)
	ms := CheckFit(ctx, item, FileFacts{Title: title, QualityID: d.Quality.ID, Size: 9 << 30, Languages: NamedLanguages(parsed.Languages, c.Languages)})
	if len(ms) != 0 {
		t.Fatalf("grab accepted (score %d, languages %v), but the import guard holds the same release: %+v", d.Score, d.Languages, ms)
	}
}

// The owner's case under a profile whose minimum score is above zero:
// a 42.4 GB file under "Size: over 10 GB" at -10000 is NOT flagged unless
// its other formats alone reach the minimum.
func TestFitFlagsFortyTwoGBUnderAMinimumAboveZero(t *testing.T) {
	p := probeHD()
	p.MinFormatScore = 100
	fmts := DefaultVideoFormats()
	for i := range fmts {
		fmts[i].ID = i + 1
		if fmts[i].Name == FormatOver10GB {
			p.FormatScores[i+1] = -10000
		}
	}
	ctx := probeCtx(p, fmts)
	ms := CheckFit(ctx, northlight, FileFacts{Title: "Northlight.2024.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1-GRP",
		QualityID: quality.Bluray1080p.ID, Size: 42_390_678_232})
	said := false
	for _, m := range ms {
		said = said || strings.Contains(m.Text, "Size: over 10 GB")
	}
	if !said {
		t.Fatalf("a 42.4 GB file scoring -10000 for its size isn't flagged for it under a minimum of 100: %+v", ms)
	}
}

// The cost of one file's check, as the library's pass makes it: the name is
// parsed once (it was four or five times).
func BenchmarkCheckFitScore(b *testing.B) {
	profiles, scores := DefaultProfiles()
	fmts := DefaultVideoFormats()
	ids := map[string]int{}
	for i := range fmts {
		fmts[i].ID = i + 1
		ids[fmts[i].Name] = i + 1
	}
	p := profiles[1]
	for name, sc := range scores[p.Name] {
		p.FormatScores[ids[name]] = sc
	}
	ctx := probeCtx(p, fmts)
	f := FileFacts{Title: "Northlight.2024.1080p.BluRay.DTS-HD.MA.7.1.x264-GRP", QualityID: quality.Bluray1080p.ID, Size: 42_390_678_232}
	for b.Loop() {
		_, _ = CheckFitScore(ctx, northlight, f)
	}
}

// The same in the library pass: importFilm stores the FILE name's
// languages (["unknown"] when the file doesn't repeat the tag), and
// FileScore takes them over the release name's, so a German copy kept under
// its release name is read as the original language and flagged by a "Not
// German" format.
func TestFitReadsTheReleasesLanguageWhenTheFileSaysNone(t *testing.T) {
	p := probeHD()
	fmts := []CustomFormat{{ID: 1, Name: "Language: Not German", Specs: []FormatSpec{
		{Name: "Not German", Implementation: SpecLanguage, Value: "4", Negate: true, Required: true}}}}
	p.FormatScores[1] = -10000
	ctx := probeCtx(p, fmts)
	scene := "Northlight.2024.GERMAN.1080p.BluRay.x264-GRP"
	stored := parser.ParseFilm("Northlight.2024.1080p.BluRay.x264-GRP").Languages // what languages_json holds
	if d := Score(ctx, northlight, cand(scene, size2(8<<30))); d.Has(CodeScoreBelowMin) {
		t.Skipf("the grab refuses it too: %v", codes(d))
	}
	if ms := CheckFit(ctx, northlight, FileFacts{Title: scene, QualityID: quality.Bluray1080p.ID, Size: 8 << 30, Languages: stored}); len(ms) != 0 {
		t.Fatalf("stored languages %v: a German copy the grab accepts is flagged: %+v", stored, ms)
	}
}

// The quality and size rules were skipped for any title that doesn't name
// its source outright; a resolution alone ("1080p", read as HDTV-1080p) is
// what the grab judged, and a file three times its limit fitted.
func TestFitHoldsAGuessedSourceToItsSizeLimit(t *testing.T) {
	p := Profile{Name: "HD-1080p", UpgradeAllowed: true, Cutoff: quality.Bluray1080p.ID, Language: "any",
		Items: Allow(DefaultLadder(), quality.HDTV1080p.ID, GroupWEB1080p, quality.Bluray1080p.ID), FormatScores: map[int]int{}}
	ctx := probeCtx(p, nil)
	item := Item{Kind: "film", ID: 1, Title: "Northlight", Year: 2024, RuntimeMin: 112, OriginalLanguage: "english"}
	_, maxB, ok := SizeLimits(ctx, item, quality.HDTV1080p.ID)
	if !ok || maxB <= 0 {
		t.Fatal("setup: no limit")
	}
	for _, title := range []string{"Northlight.2024.1080p.x264-GRP", "Northlight.2024.1080p.HDTV.x264-GRP"} {
		if ms := CheckFit(ctx, item, FileFacts{Title: title, QualityID: quality.HDTV1080p.ID, Size: int64(maxB * 3)}); len(ms) == 0 {
			t.Errorf("%s: three times its size limit, and it fits", title)
		}
	}
}

// A quality the caller knows (the grab judged it, the file's own name
// states it) is judged whatever the title says.
func TestFitJudgesAStatedQualityUnderATitleWithNone(t *testing.T) {
	ctx := probeCtx(probeHD(), nil)
	f := FileFacts{Title: "Northlight", QualityID: quality.Remux2160p.ID, Size: 58 << 30}
	if ms := CheckFit(ctx, northlight, f); len(ms) != 0 {
		t.Fatalf("setup: a title with no quality is judged: %+v", ms)
	}
	f.QualityStated = true
	if ms := CheckFit(ctx, northlight, f); len(ms) == 0 || ms[0].Code != CodeQualityNotAllowed {
		t.Fatalf("a stated Remux-2160p under HD-1080p: %+v", ms)
	}
}

// The length read from a file counts up to twice its title's runtime (six
// hours with none known): a length read wrong doesn't make any size fit.
func TestJudgedRuntimeTakesTheFilesLengthWithinBounds(t *testing.T) {
	for _, c := range []struct{ runtime, own, want int }{
		{112, 0, 112}, {112, 100, 112}, {50, 100, 100}, {50, 1200, 100}, {0, 95, 95}, {0, 1200, 360}, {200, 500, 360},
	} {
		if got := JudgedRuntime(c.runtime, c.own); got != c.want {
			t.Errorf("JudgedRuntime(%d, %d) = %d, want %d", c.runtime, c.own, got, c.want)
		}
	}
}
