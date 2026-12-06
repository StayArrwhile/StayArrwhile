package importer

// The import guard against what a sign-off review found it got wrong: each
// test failed before its fix.

import (
	"context"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

var guardNow = time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC)

var guardFilm = decision.Item{Kind: "film", ID: 1, Title: "Northlight", Year: 2024, TMDbID: 812001, RuntimeMin: 112, OriginalLanguage: "english"}

// guardCtx is HD-1080p with the default formats, those named scored as
// given.
func guardCtx(scores map[string]int) *decision.Context {
	fmts := decision.DefaultVideoFormats()
	byID := map[int]int{}
	for i := range fmts {
		fmts[i].ID = i + 1
		if s, ok := scores[fmts[i].Name]; ok {
			byID[i+1] = s
		}
	}
	defs := map[int]decision.QualityDefinition{}
	for _, d := range decision.DefaultDefinitions() {
		defs[d.QualityID] = d
	}
	p := decision.Profile{Name: "HD-1080p", UpgradeAllowed: true, Cutoff: quality.Bluray1080p.ID, Language: "any",
		Items: decision.Allow(decision.DefaultLadder(), decision.GroupWEB1080p, quality.Bluray1080p.ID), FormatScores: byID}
	return &decision.Context{Now: guardNow, Profile: p, Definitions: defs, Formats: fmts,
		DelayProfiles: []decision.DelayProfile{decision.DefaultDelayProfile()}, Settings: decision.DefaultSettings(), Search: "manual", FreeSpace: -1}
}

func guardGrab(dctx *decision.Context, title string, size int64) decision.Decision {
	return decision.Score(dctx, guardFilm, decision.Candidate{GUID: title, Title: title, Indexer: "Harbour", IndexerID: 1, Protocol: decision.Usenet,
		Size: size, PublishDate: guardNow.Add(-48 * time.Hour)})
}

// chosenDespite compared rejection CODES, and every format reason has the
// same one (cf_score_below_min). A person who grabbed an x265 release by
// hand over "x265 scores -100" was taken to have chosen its size too: the
// release said 8 GiB, the file is 42 GiB, "Size: over 10 GB" scores it
// -10000, and the guard let it in (kept) without a word.
func TestFitGuardHoldsAFileBiggerThanTheHandGrabbedReleaseSaid(t *testing.T) {
	dctx := guardCtx(map[string]int{decision.FormatX265HD: -100, decision.FormatOver10GB: -10000})
	title := "Northlight.2024.1080p.BluRay.x265-GRP"
	grabbed := guardGrab(dctx, title, 8<<30)
	if !grabbed.Has(decision.CodeScoreBelowMin) || grabbed.Score != -100 {
		t.Fatalf("setup: wanted the release refused for x265 alone: score %d, %+v", grabbed.Score, grabbed.Rejections)
	}
	// Grabbed by hand (GrabManual keeps the decision, rejections and all);
	// the file that arrives is 42 GiB.
	keep, hold := fitVerdict(dctx, guardFilm, decision.FileFacts{Title: title, QualityID: grabbed.Quality.ID, Size: 42 << 30}, grabbed, Options{})
	if !hold {
		t.Fatalf("a 42 GiB file under an 8 GiB release went in kept, because its release was grabbed over x265: %+v", keep)
	}
	// The size the release said, over the same format: the person saw it.
	keep, hold = fitVerdict(dctx, guardFilm, decision.FileFacts{Title: title, QualityID: grabbed.Quality.ID, Size: 8 << 30}, grabbed, Options{})
	if hold || len(keep) == 0 {
		t.Fatalf("a hand grab over x265, at the size it said, is held (or not kept): %v %+v", hold, keep)
	}
}

// "Import anyway" is one switch for every card. Pressed on a card about
// something else (which film this is, not an upgrade), it skipped the fit
// hold too, and the file went in kept though the person never saw why it
// doesn't fit. Only the doesn't-fit card's own answer lets it in.
func TestFitGuardLetsAFileInOnlyFromItsOwnCard(t *testing.T) {
	dctx := guardCtx(map[string]int{decision.FormatOver10GB: -10000})
	title := "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP"
	grabbed := guardGrab(dctx, title, 8<<30)
	f := decision.FileFacts{Title: title, QualityID: grabbed.Quality.ID, Size: 12 << 30}
	for _, answered := range []string{"", "name_mismatch", "not_upgrade", CodeWrongAudio} {
		if keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{Force: true, Answered: answered}); !hold {
			t.Errorf("Import anyway on the %q card lets in a file that doesn't fit: %+v", answered, keep)
		}
	}
	keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{Force: true, Answered: CodeDoesntFit})
	if hold || len(keep) == 0 {
		t.Fatalf("Import anyway on the doesn't-fit card: held %v, kept %+v", hold, keep)
	}
}

// The guard judged a file by its title's runtime only: a double-length
// episode (or an extended cut) the size of two was held, and left out of a
// pack. A size reason now asks the file's own length first.
func TestFitGuardJudgesAFileOnItsOwnLength(t *testing.T) {
	dctx := guardCtx(nil)
	title := "Northlight.2024.1080p.BluRay.x264-GRP"
	grabbed := guardGrab(dctx, title, 8<<30)
	short := guardFilm
	short.RuntimeMin = 50
	_, maxB, ok := decision.SizeLimits(dctx, short, quality.Bluray1080p.ID)
	if !ok || maxB <= 0 {
		t.Fatalf("setup: no size limit for Bluray-1080p: %v %v", maxB, ok)
	}
	f := decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: int64(maxB * 1.5)}
	probed := 0
	im := &Importer{Probe: func(context.Context, string) (mediainfo.Facts, error) {
		probed++
		return mediainfo.Facts{Duration: 100 * 60}, nil
	}}
	if _, hold := fitVerdict(dctx, short, f, grabbed, Options{}); !hold {
		t.Fatal("setup: the file isn't over the 50-minute limit")
	}
	if keep, hold := im.judge(context.Background(), dctx, short, f, "/downloads/Northlight/n.mkv", grabbed, Options{}); hold || keep != nil {
		t.Fatalf("a 100-minute file the size of 100 minutes is held for a 50-minute runtime: %+v", keep)
	}
	if probed != 1 {
		t.Errorf("probed %d times", probed)
	}
	// A file that fits isn't probed for it.
	probed = 0
	if _, hold := im.judge(context.Background(), dctx, short, decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: 4 << 30},
		"/downloads/Northlight/n.mkv", grabbed, Options{}); hold || probed != 0 {
		t.Fatalf("a file that fits: held %v, probed %d", hold, probed)
	}
}

// A download grabbed under a time-boxed override (Remux-2160p let in for
// this film) that runs out before the import was held for its quality,
// though the grab took that quality. A file whose quality isn't the one
// the grab took is still held for it.
func TestFitGuardDoesntHoldAQualityTheGrabTook(t *testing.T) {
	dctx := guardCtx(nil)
	title := "Northlight.2024.2160p.UHD.BluRay.REMUX.HEVC.DTS-HD.MA.7.1-GRP"
	over := *dctx
	over.Profile.Items = decision.Allow(decision.DefaultLadder(), decision.GroupWEB1080p, quality.Bluray1080p.ID, quality.Remux2160p.ID)
	grabbed := guardGrab(&over, title, 58<<30)
	if grabbed.Has(decision.CodeQualityNotAllowed) || grabbed.Quality.ID != quality.Remux2160p.ID {
		t.Fatalf("setup: wanted Remux-2160p taken under the override: %s %+v", grabbed.Quality.Name, grabbed.Rejections)
	}
	f := decision.FileFacts{Title: title, QualityID: quality.Remux2160p.ID, Size: 58 << 30}
	for _, m := range decision.CheckFit(dctx, guardFilm, f) {
		if m.Code != decision.CodeQualityNotAllowed {
			t.Fatalf("setup: the file breaks the profile otherwise too: %+v", m)
		}
	}
	if keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{}); hold || keep != nil {
		t.Fatalf("a quality the grab took (under an override since run out) holds the import: %+v", keep)
	}
	// The release said 1080p; the file is a 2160p remux: not what the grab took.
	said := guardGrab(dctx, "Northlight.2024.1080p.BluRay.x264-GRP", 58<<30)
	if _, hold := fitVerdict(dctx, guardFilm, f, said, Options{}); !hold {
		t.Fatal("a file of a quality the grab never judged went in")
	}
}
