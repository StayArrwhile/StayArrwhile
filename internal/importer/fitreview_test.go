package importer

// The import guard against what a sign-off review found it got wrong: each
// test failed before its fix.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/mediainfo"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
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
	keep, hold := fitVerdict(dctx, guardFilm, decision.FileFacts{Title: title, QualityID: grabbed.Quality.ID, Size: 42 << 30}, grabbed, Options{}, 0)
	if !hold {
		t.Fatalf("a 42 GiB file under an 8 GiB release went in kept, because its release was grabbed over x265: %+v", keep)
	}
	// The size the release said, over the same format: the person saw it.
	keep, hold = fitVerdict(dctx, guardFilm, decision.FileFacts{Title: title, QualityID: grabbed.Quality.ID, Size: 8 << 30}, grabbed, Options{}, 0)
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
		if keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{Answered: []string{answered}}, 0); !hold {
			t.Errorf("Import anyway on the %q card lets in a file that doesn't fit: %+v", answered, keep)
		}
	}
	keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{Answered: []string{"name_mismatch", CodeDoesntFit}}, 0)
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
	if _, hold := fitVerdict(dctx, short, f, grabbed, Options{}, 0); !hold {
		t.Fatal("setup: the file isn't over the 50-minute limit")
	}
	if keep, hold := im.judge(context.Background(), dctx, short, f, "/downloads/Northlight/n.mkv", grabbed, Options{}, 0); hold || keep != nil {
		t.Fatalf("a 100-minute file the size of 100 minutes is held for a 50-minute runtime: %+v", keep)
	}
	if probed != 1 {
		t.Errorf("probed %d times", probed)
	}
	// A length read wrong (twenty hours) counts for no more than twice the
	// runtime: a file the size of 150 minutes is still held.
	long := &Importer{Probe: func(context.Context, string) (mediainfo.Facts, error) {
		return mediainfo.Facts{Duration: 20 * 3600}, nil
	}}
	huge := decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: int64(maxB * 3)}
	if keep, hold := long.judge(context.Background(), dctx, short, huge, "/downloads/Northlight/n.mkv", grabbed, Options{}, 0); !hold {
		t.Fatalf("a twenty-hour reading lets in a file three times the limit: %+v", keep)
	}
	// A file that fits isn't probed for it.
	probed = 0
	if _, hold := im.judge(context.Background(), dctx, short, decision.FileFacts{Title: title, QualityID: quality.Bluray1080p.ID, Size: 4 << 30},
		"/downloads/Northlight/n.mkv", grabbed, Options{}, 0); hold || probed != 0 {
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
	if keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{}, 0); hold || keep != nil {
		t.Fatalf("a quality the grab took (under an override since run out) holds the import: %+v", keep)
	}
	// The release said 1080p; the file is a 2160p remux: not what the grab took.
	said := guardGrab(dctx, "Northlight.2024.1080p.BluRay.x264-GRP", 58<<30)
	if _, hold := fitVerdict(dctx, guardFilm, f, said, Options{}, 0); !hold {
		t.Fatal("a file of a quality the grab never judged went in")
	}
}

// "Import anyway" on the doesn't-fit card skipped the audio check after
// it: that card says nothing of the audio. Every card's answer settles its
// own check and no other, whatever the order the cards came in, and
// whichever try of the import carries it (the release review found an
// answer counted only on the try its button queued, and one card's answer
// settling the name, upgrade and audio checks all at once).
func TestEachAnswerSettlesItsOwnCheckOnly(t *testing.T) {
	checks := []string{CodeDoesntFit, CodeKeptFile, CodeNotUpgrade, CodeNameMismatch, CodeWrongAudio, CodeLowConfidence, CodeRecycleFailed}
	// The checks themselves: a file that doesn't fit ("Size: over 10 GB"),
	// a copy that isn't an upgrade over the file (a better one came first),
	// and a copy over a file a person keeps.
	dctx := guardCtx(map[string]int{decision.FormatOver10GB: -10000})
	title := "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP"
	grabbed := guardGrab(dctx, title, 8<<30)
	big := decision.FileFacts{Title: title, QualityID: grabbed.Quality.ID, Size: 12 << 30}
	webdl := parser.QualityResult{Quality: grabbed.Quality, Revision: quality.Revision{Version: 1}}
	better := &decision.ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: quality.Revision{Version: 1}}
	kept := &decision.ExistingFile{QualityID: quality.WEBDL720p.ID, Revision: quality.Revision{Version: 1}, Kept: true}
	for _, answered := range [][]string{nil, {CodeDoesntFit}, {CodeNameMismatch, CodeDoesntFit}, {CodeDoesntFit, CodeWrongAudio},
		{CodeNameMismatch}, {CodeWrongAudio}, {CodeKeptFile}, {CodeNotUpgrade}, {CodeRecycleFailed}} {
		o := Options{}.with(answered) // carried by the download into a try with no answers of its own
		for _, code := range checks {
			if got, want := o.settled(code), slices.Contains(answered, code); got != want {
				t.Errorf("answered %v: the %s check settled %v, want %v", answered, code, got, want)
			}
		}
		if o.DeleteOld != slices.Contains(answered, CodeRecycleFailed) {
			t.Errorf("answered %v: the old file deleted for good %v", answered, o.DeleteOld)
		}
		if _, hold := fitVerdict(dctx, guardFilm, big, grabbed, o, 0); hold == slices.Contains(answered, CodeDoesntFit) {
			t.Errorf("answered %v: a file that doesn't fit held %v", answered, hold)
		}
		if b := notUpgrade(dctx, better, webdl, 0, "GRP", false, nil, o); (b == nil) != slices.Contains(answered, CodeNotUpgrade) {
			t.Errorf("answered %v: a copy that isn't an upgrade held %+v", answered, b)
		}
		b := notUpgrade(dctx, kept, webdl, 0, "GRP", false, nil, o)
		if (b == nil) != slices.Contains(answered, CodeKeptFile) || (b != nil && b.Code != CodeKeptFile) {
			t.Errorf("answered %v: a copy over a kept file held %+v", answered, b)
		}
	}
	// The download's answers and the try's own are one list, each once.
	if o := (Options{Answered: []string{CodeDoesntFit, CodeWrongAudio}}).with([]string{CodeDoesntFit}); !slices.Equal(o.Answered, []string{CodeDoesntFit, CodeWrongAudio}) {
		t.Errorf("answers %v", o.Answered)
	}
}

// A pack grabbed by hand over a size format: its episodes are never one
// size, so it goes by its videos all told against the size it was listed
// at. A pack that adds up was seen, every file of it (held each to an even
// share, three of ten were left out); a pack bigger than it said, or a
// download whose only file holds fewer episodes than the grab counted,
// isn't what the person saw.
func TestFitGuardHoldsAPackToTheSizeItWasListedAt(t *testing.T) {
	dctx := guardCtx(map[string]int{decision.FormatOver10GB: -10000})
	var over int
	for _, f := range dctx.Formats {
		if f.Name == decision.FormatOver10GB {
			over = f.ID
		}
	}
	pack := "Undertow.S01.1080p.WEB-DL.DDP5.1.H.264-GRP"
	grabbed := decision.Decision{Candidate: decision.Candidate{Title: pack, Size: 20 << 30}, Quality: quality.WEBDL1080p,
		Formats:    []decision.FormatMatch{{ID: over, Name: decision.FormatOver10GB, Score: -10000}},
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin}}, EpisodeIDs: []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}}
	ms := []decision.Misfit{{Code: decision.CodeScoreBelowMin, FormatID: over}, {Code: decision.CodeScoreBelowMin}}
	ep := decision.Item{Kind: "episode", ID: 9, RuntimeMin: 45, EpisodeIDs: []int64{3}}
	file := func(size int64) decision.FileFacts {
		return decision.FileFacts{Title: pack, QualityID: quality.WEBDL1080p.ID, Size: size}
	}
	for _, c := range []struct {
		what        string
		item        decision.Item
		size, whole int64
		seen        bool
	}{
		{"an episode of a pack that adds up", ep, 2 << 30, 20 << 30, true},
		{"a double-length opener of a pack that adds up", ep, 4 << 30, 20 << 30, true},
		{"one episode that is most of a pack that adds up (its size limit is apart)", ep, 12 << 30, 20 << 30, true},
		{"the download's only file, one episode of a pack of ten", ep, 20 << 30, 20 << 30, false},
		{"the download's only file, holding every episode", decision.Item{Kind: "episode", ID: 9, RuntimeMin: 450, EpisodeIDs: grabbed.EpisodeIDs}, 20 << 30, 20 << 30, true},
		{"an episode of a pack bigger than it said", ep, 2 << 30, 30 << 30, false},
		{"a two-episode file of a pack that adds up", decision.Item{Kind: "episode", ID: 9, RuntimeMin: 90, EpisodeIDs: []int64{3, 4}}, 6 << 30, 20 << 30, true},
	} {
		if got := chosenDespite(dctx, c.item, file(c.size), grabbed, ms, c.whole); got != c.seen {
			t.Errorf("%s: taken as seen %v, want %v", c.what, got, c.seen)
		}
	}
}

// The same with the pack's real files: ten episodes of a 150 GiB pack, 12.5
// to 17.5 GiB, adding up to what it was listed at, all go in, kept.
func TestFitGuardKeepsAPackThatAddsUpToWhatItWasListedAt(t *testing.T) {
	dctx := guardCtx(map[string]int{decision.FormatOver10GB: -10000})
	var over int
	for _, f := range dctx.Formats {
		if f.Name == decision.FormatOver10GB {
			over = f.ID
		}
	}
	dctx.Profile.Items = decision.Allow(decision.DefaultLadder(), decision.GroupWEB1080p, quality.Bluray1080p.ID, quality.Remux1080p.ID)
	pack := "Undertow.S01.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1-GRP"
	gib := []float64{12.5, 13, 14, 14.5, 15, 15, 15.5, 16, 17, 17.5}
	ids := []int64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	grabbed := decision.Decision{Candidate: decision.Candidate{Title: pack, Size: 150 << 30}, Quality: quality.Remux1080p, Parsed: parser.ParseEpisode(pack),
		Formats:    []decision.FormatMatch{{ID: over, Name: decision.FormatOver10GB, Score: -10000}},
		Rejections: []decision.Rejection{{Code: decision.CodeScoreBelowMin}}, EpisodeIDs: ids}
	var whole int64
	for _, g := range gib {
		whole += int64(g * (1 << 30))
	}
	for i, g := range gib {
		name := fmt.Sprintf("/downloads/x/Undertow.S01E%02d.1080p.BluRay.REMUX.AVC.DTS-HD.MA.5.1-GRP.mkv", i+1)
		item := decision.Item{Kind: "episode", ID: 9, RuntimeMin: 55, OriginalLanguage: "english", EpisodeIDs: []int64{ids[i]}}
		f := grabFacts(item, pack, grabbed, nil, quality.Remux1080p, FileInfo{Name: name, Size: int64(g * (1 << 30))})
		keep, hold := fitVerdict(dctx, item, f, grabbed, Options{}, whole)
		if hold {
			t.Errorf("E%02d (%.1f GiB) of a 150 GiB pack that adds up is left out: %s", i+1, g, misfitWords(keep))
		} else if len(keep) == 0 {
			t.Errorf("E%02d goes in, but not kept", i+1)
		}
	}
}

// What QualityStated opens: imports the grab took, at the size the release
// said, aren't held, whatever the file is called.
func TestFitGuardDoesntHoldWhatTheGrabTookAtItsSize(t *testing.T) {
	dctx := guardCtx(nil)
	for _, c := range []struct{ release, file string }{
		{"Northlight.2024.1080p.BluRay.x264-GRP", "Northlight.2024.1080p.BluRay.x264-GRP.mkv"},
		{"Northlight.2024.1080p.BluRay.x264-GRP", "grp-northlight-1080p.mkv"},
		{"Northlight.2024.1080p.BluRay.x264-GRP", "a8f3e2c1b9d04f6e.mkv"},
		{"Northlight.2024.1080p.WEB.h264-GRP", "northlight.2024.1080p.web.h264-grp.mkv"},
		{"Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", "Northlight.mkv"},
	} {
		grabbed := guardGrab(dctx, c.release, 8<<30)
		if !grabbed.Accepted() {
			t.Fatalf("setup: %s: %+v", c.release, grabbed.Rejections)
		}
		// The quality as importFilm works it out.
		parsed := parser.ParseFilm(strings.TrimSuffix(c.file, ".mkv"))
		q := parsed.Quality
		if fromFile := parser.ParseQuality(c.file); fromFile.Named() {
			q = fromFile
		}
		q = parser.FileQuality(q, grabbedQuality(grabbed))
		f := grabFacts(guardFilm, c.release, grabbed, parsed.Languages, q.Quality, FileInfo{Name: "/downloads/x/" + c.file, Size: 8 << 30})
		if keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{}, 0); hold {
			t.Errorf("%s holding %s: held: %s", c.release, c.file, misfitWords(keep))
		}
	}
}

func withFrenchFormat(dctx *decision.Context, score int) {
	dctx.Formats = append(dctx.Formats, decision.CustomFormat{ID: 99, Name: "Language: French",
		Specs: []decision.FormatSpec{{Name: "French", Implementation: decision.SpecLanguage, Value: "2"}}})
	dctx.Profile.FormatScores[99] = score
}

// The guard read the release name's languages from the raw name, where the
// grab masks the title: a film with a language word in its title was
// English to the grab and French to the import guard, held under a
// "French" format scored below zero, and stored as French.
func TestFitGuardDoesntReadATitleWordAsTheFilesLanguage(t *testing.T) {
	dctx := guardCtx(nil)
	withFrenchFormat(dctx, -10000)
	item := decision.Item{Kind: "film", ID: 2, Title: "The French Lantern", Year: 2021, TMDbID: 812099, RuntimeMin: 108, OriginalLanguage: "english"}
	title := "The.French.Lantern.2021.1080p.BluRay.x264-GRP"
	grabbed := decision.Score(dctx, item, decision.Candidate{GUID: title, Title: title, Indexer: "Harbour", IndexerID: 1, Protocol: decision.Usenet,
		Size: 8 << 30, PublishDate: guardNow.Add(-48 * time.Hour)})
	if !grabbed.Accepted() || grabbed.Score != 0 {
		t.Fatalf("setup: the grab should take it at score 0: score %d langs %v rejections %+v", grabbed.Score, grabbed.Languages, grabbed.Rejections)
	}
	fromFile := parser.ParseFilm(title).Languages // the file repeats the release's name
	f := grabFacts(item, title, grabbed, fromFile, grabbed.Quality, FileInfo{Name: "/downloads/" + title + "/" + title + ".mkv", Size: 8 << 30})
	if keep, hold := fitVerdict(dctx, item, f, grabbed, Options{}, 0); hold {
		t.Errorf("the grab took it (score %d), the import is held: %s", grabbed.Score, misfitWords(keep))
	}
	if got := fileLanguages(item, title, grabbed, fromFile); len(got) != 1 || got[0] != parser.LangUnknown {
		t.Errorf("languages_json would store %v for an English film whose name states no language", got)
	}
	// With no grab to go by (an import by hand), the name is read the same way.
	if got := fileLanguages(item, title, decision.Decision{}, fromFile); len(got) != 1 || got[0] != parser.LangUnknown {
		t.Errorf("an import by hand reads %v", got)
	}
	// Whatever the file is called: as importFilm reads it, its own name's
	// parse, unless that doesn't read as this film, and then the release's.
	for _, file := range []string{"The.French.Lantern.1080p.BluRay.x264-GRP", "the.french.lantern.2021.1080p.bluray.x264-grp",
		"grp-thefrenchlantern-1080p", "The French Lantern (2021)", "The French Lantern"} {
		own := parser.ParseFilm(file)
		if own.Title == "" || parser.CleanTitle(own.Title) != parser.CleanTitle(item.Title) {
			own = parser.ParseFilm(title)
		}
		f := grabFacts(item, title, grabbed, own.Languages, grabbed.Quality, FileInfo{Name: "/downloads/x/" + file + ".mkv", Size: 8 << 30})
		if keep, hold := fitVerdict(dctx, item, f, grabbed, Options{}, 0); hold {
			t.Errorf("%s: the grab took it, the import is held: %s", file, misfitWords(keep))
		}
	}
	// A FRENCH release of it whose file doesn't repeat the word is French.
	fr := "The.French.Lantern.2021.FRENCH.1080p.BluRay.x264-GRP"
	g2 := decision.Score(dctx, item, decision.Candidate{GUID: fr, Title: fr, Indexer: "Harbour", IndexerID: 1, Protocol: decision.Usenet,
		Size: 8 << 30, PublishDate: guardNow.Add(-48 * time.Hour)})
	if got := fileLanguages(item, fr, g2, fromFile); len(got) != 1 || got[0] != "french" {
		t.Errorf("a FRENCH release whose file doesn't repeat it is kept as %v", got)
	}
}

// The same for an episode: the grab reads languages after the episode
// numbering, with the episode's title masked.
func TestFitGuardDoesntReadAnEpisodeTitleWordAsTheFilesLanguage(t *testing.T) {
	ep := decision.Item{Kind: "episode", ID: 9}
	for _, title := range []string{"Russian.Harbour.S01E02.1080p.WEB.h264-GRP", "Harbour.Lights.S01E05.The.French.Connection.1080p.WEB.h264-GRP",
		"Harbour Lights - 1x05 - The French Connection", "Harbour.Lights.S01E05.The.French.Connection", "[GRP] Russian Harbour - 05 [1080p]"} {
		grab := parser.ParseEpisode(title).Languages
		if got := fileLanguages(ep, title, decision.Decision{}, grab); len(got) != 1 || got[0] != parser.LangUnknown {
			t.Errorf("%s: the grab reads %v, the import guard judges and stores %v", title, grab, got)
		}
		if got := fileLanguages(ep, title, decision.Decision{Candidate: decision.Candidate{Title: title}, Parsed: parser.ParseEpisode(title)}, grab); len(got) != 1 || got[0] != parser.LangUnknown {
			t.Errorf("%s, grabbed: stores %v", title, got)
		}
	}
}

// The quality and size rules were skipped for a release naming no source
// ("1080p" alone, which the grab judged as HDTV-1080p on the size it
// listed): a file three times the limit went in unheld.
func TestFitGuardHoldsAGuessedSourceReleaseToItsSizeLimit(t *testing.T) {
	dctx := guardCtx(nil)
	dctx.Profile.Items = decision.Allow(decision.DefaultLadder(), quality.HDTV1080p.ID, decision.GroupWEB1080p, quality.Bluray1080p.ID)
	title := "Northlight.2024.1080p.x264-GRP"
	grabbed := guardGrab(dctx, title, 8<<30)
	if !grabbed.Accepted() {
		t.Fatalf("setup: the grab should take it: %s %+v", grabbed.Quality.Name, grabbed.Rejections)
	}
	_, maxB, ok := decision.SizeLimits(dctx, guardFilm, grabbed.Quality.ID)
	if !ok || maxB <= 0 {
		t.Fatalf("setup: no size limit for %s", grabbed.Quality.Name)
	}
	big := int64(maxB * 3)
	if again := guardGrab(dctx, title, big); !again.Has(decision.CodeSizeTooLarge) {
		t.Fatalf("setup: the grab takes it at %s too: %+v", decision.FormatBytes(big), again.Rejections)
	}
	f := grabFacts(guardFilm, title, grabbed, parser.ParseFilm(title).Languages, grabbed.Quality, FileInfo{Name: "/downloads/n/" + title + ".mkv", Size: big})
	if keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{}, 0); !hold {
		t.Errorf("a %s file (limit %s for %s, listed as 8 GiB) goes in unheld: %+v", decision.FormatBytes(big), decision.FormatBytes(int64(maxB)), grabbed.Quality.Name, keep)
	}
	// The same release at the size it said still goes in.
	f = grabFacts(guardFilm, title, grabbed, parser.ParseFilm(title).Languages, grabbed.Quality, FileInfo{Name: "/downloads/n/" + title + ".mkv", Size: 8 << 30})
	if keep, hold := fitVerdict(dctx, guardFilm, f, grabbed, Options{}, 0); hold {
		t.Errorf("the same release at 8 GiB is held: %s", misfitWords(keep))
	}
}

// A release whose name gives no quality, holding a file whose own name
// states Remux-2160p: the file is judged by the quality its name states.
func TestFitGuardJudgesTheQualityTheFilesOwnNameStates(t *testing.T) {
	dctx := guardCtx(nil)
	release := "Northlight"
	video := FileInfo{Name: "/downloads/Northlight/Northlight.2024.2160p.UHD.BluRay.REMUX.HEVC.DTS-HD.MA.7.1-GRP.mkv", Size: 58 << 30}
	f := grabFacts(guardFilm, release, decision.Decision{}, nil, quality.Remux2160p, video)
	keep, hold := fitVerdict(dctx, guardFilm, f, decision.Decision{}, Options{}, 0)
	if !hold || !strings.Contains(misfitWords(keep), "above anything") {
		t.Fatalf("a Remux-2160p file under HD-1080p goes in because its release's name gives no quality: %v %+v", hold, keep)
	}
	// A file whose quality is only its extension's guess still isn't held to it.
	plain := FileInfo{Name: "/downloads/Northlight/Northlight.mkv", Size: 58 << 30}
	if f := grabFacts(guardFilm, release, decision.Decision{}, nil, quality.WEBDL720p, plain); f.QualityStated {
		t.Errorf("an extension's guess counts as a stated quality: %+v", f)
	}
}
