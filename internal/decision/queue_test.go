package decision

import (
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// defaultProfile is one of the factory profiles with the factory formats
// and their scores.
func defaultProfile(t *testing.T, name string) (Profile, []CustomFormat) {
	t.Helper()
	ps, scores := DefaultProfiles()
	fs := DefaultVideoFormats()
	for i := range fs {
		fs[i].ID = i + 1
	}
	for i, p := range ps {
		if p.Name != name {
			continue
		}
		p.ID = i + 1
		p.FormatScores = map[int]int{}
		for _, f := range fs {
			if sc, ok := scores[name][f.Name]; ok {
				p.FormatScores[f.ID] = sc
			}
		}
		return p, fs
	}
	t.Fatalf("no profile %s", name)
	return Profile{}, nil
}

// TestQueueJudgesTheQueuedReleaseAsTheFile is audit R1-2 (field notes item
// 125): with a release already downloading, the queue check let through
// anything ranked or scored higher, without the cutoff or the minimum
// score step, and the importer later turned that second download down as
// "not an upgrade any more": a whole release downloaded for nothing. The
// queued release is now judged as if it were the file, as in Radarr and
// Sonarr, so only a real upgrade over it is grabbed beside it.
func TestQueueJudgesTheQueuedReleaseAsTheFile(t *testing.T) {
	film := Item{Kind: "film", ID: 3, Title: "Film", Year: 2010, OriginalLanguage: "english"}
	for _, c := range []struct {
		name, profile string
		queued        Queued
		release       string
		gb            float64
		want          bool
	}{
		{"x265 over a queued x264 at the score cutoff (HD Space Saver)", ProfileHDSpaceSaver,
			Queued{Title: "Film.2010.1080p.WEB-DL.x264-GRP", QualityID: quality.WEBDL1080p.ID, Revision: quality.Revision{Version: 1}, Progress: 0.4},
			"Film.2010.1080p.WEB-DL.x265-GRP2", 4, false},
		{"a Remux-2160p over a queued Bluray-1080p at the cutoff (Any)", ProfileAny,
			Queued{Title: "Film.2010.1080p.BluRay.x264-GRP", QualityID: quality.Bluray1080p.ID, Revision: quality.Revision{Version: 1}, Progress: 0.4},
			"Film.2010.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.7.1.Atmos-GRP2", 60, false},
		{"a Bluray-1080p over a queued WEBDL-720p below the cutoff (Any)", ProfileAny,
			Queued{Title: "Film.2010.720p.WEB-DL.x264-GRP", QualityID: quality.WEBDL720p.ID, Revision: quality.Revision{Version: 1}, Progress: 0.4},
			"Film.2010.1080p.BluRay.x264-GRP2", 10, true},
		// A 2160p whose name gives no source counts just below Bluray-1080p,
		// a place above the queued WEB-DL and under the cutoff, but it never
		// replaces a known source: the importer turns it down once the WEB-DL
		// is the file, so it isn't grabbed beside it.
		{"a 2160p that names no source beside a queued WEBDL-1080p (Any)", ProfileAny,
			Queued{Title: "Film.2010.1080p.WEB-DL.DDP5.1.H.264-FLUX", QualityID: quality.WEBDL1080p.ID, Revision: quality.Revision{Version: 1}, Group: "FLUX", Progress: 0.4},
			"Film.2010.2160p.x265-GRP", 12, false},
		{"a Bluray-1080p beside a queued 2160p that names no source (Any)", ProfileAny,
			Queued{Title: "Film.2010.2160p.x265-GRP", QualityID: quality.HDTV2160p.ID, Revision: quality.Revision{Version: 1}, Group: "GRP", Progress: 0.4},
			"Film.2010.1080p.BluRay.x264-GRP2", 10, true},
	} {
		for _, search := range []string{"auto", "rss"} {
			t.Run(c.name+" ("+search+")", func(t *testing.T) {
				p, fs := defaultProfile(t, c.profile)
				ctx := &Context{Now: now, Profile: p, Definitions: defs(), Formats: fs,
					DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: search, FreeSpace: -1}
				q := c.queued
				ctx.InQueue = func(Item) *Queued { return &q }
				d := one(t, ctx, film, cand(c.release, size(c.gb)))
				if d.Accepted() != c.want {
					t.Fatalf("accepted %v, want %v: %s score %d, %v", d.Accepted(), c.want, d.Quality.Name, d.Score, codes(d))
				}
				// What the importer asks once the queued one is the file
				// (importer.notUpgrade): the two agree, both ways.
				ex := &ExistingFile{QualityID: q.QualityID, Revision: q.Revision, CFScore: q.Score, ReleaseGroup: q.Group,
					SourceGuessed: ParseFor(film, q.Title).Quality.SourceGuessed}
				imports := IsUpgradeOf(p, ex, d.Quality.ID, d.Parsed.Quality.SourceGuessed, d.Score, d.Revision, d.Parsed.ReleaseGroup, false,
					ctx.Settings.PropersAndRepacks)
				if d.Accepted() != imports {
					t.Errorf("grabbed beside the queued release: %v; the importer takes it over that release: %v", d.Accepted(), imports)
				}
			})
		}
	}
}

// TestEpisodeTitleWordsAreNotTags is audit R1-5 (field notes item 125) in
// the engine: an episode whose title holds a language word ("The Chinese
// Restaurant") or "Sample" was rejected for good on the default TV
// profile, so automatic searches never grabbed it.
func TestEpisodeTitleWordsAreNotTags(t *testing.T) {
	p, fs := defaultProfile(t, ProfileTVHD1080p)
	ctx := &Context{Now: now, Profile: p, Definitions: defs(), Formats: fs,
		DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
	it := Item{Kind: "episode", Title: "Undertow", Season: 2, Episodes: []int{11}, EpisodeIDs: []int64{211}, Label: "S02E11", OriginalLanguage: "english"}
	for _, title := range []string{"Undertow.S02E11.The.Chinese.Restaurant.1080p.WEB.h264-GRP", "Undertow.S02E11.Free.Sample.1080p.WEB.h264-GRP"} {
		if d := one(t, ctx, it, cand(title, size(2))); !d.Accepted() {
			t.Errorf("%s rejected: languages %v, %v", title, d.Languages, codes(d))
		}
	}
}

// TestYearlessFilmNames is audit R1-10 (field notes item 125, unsure,
// decided here): a film release with no year ("Dune.2160p…") is still
// taken for the one film of that title in the library, but not when the
// library holds two (a remake), unless the indexer's id says which. Then
// it can't tell which (ambiguous_item), which Override may still take; it
// isn't another film (unknown_item), which nothing may.
func TestYearlessFilmNames(t *testing.T) {
	ctx := &Context{Now: now, Profile: profile("HD-1080p"), Definitions: defs(), DelayProfiles: []DelayProfile{DefaultDelayProfile()},
		Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
	ctx.Profile.FormatScores = map[int]int{}
	only := Item{Kind: "film", ID: 1, Title: "Harbour Light", Year: 1984, TMDbID: 501, OriginalLanguage: "english"}
	remade := Item{Kind: "film", ID: 2, Title: "Harbour Light", Year: 1984, TMDbID: 501, OriginalLanguage: "english", SameTitleYears: []int{2021}}
	name := "Harbour.Light.1080p.BluRay.x264-GRP"
	refused := func(d Decision) bool { return d.Has(CodeUnknownItem) || d.Has(CodeAmbiguousItem) }
	if d := one(t, ctx, only, cand(name, size(10))); refused(d) {
		t.Errorf("the only film of that title refused a yearless name: %v", codes(d))
	}
	if d := one(t, ctx, remade, cand(name, size(10))); !d.Has(CodeAmbiguousItem) || d.Has(CodeUnknownItem) {
		t.Errorf("a yearless name for one of two same-titled films: %v, want ambiguous_item alone", codes(d))
	}
	withID := cand(name, size(10))
	withID.TMDbID = 501
	if d := one(t, ctx, remade, withID); refused(d) {
		t.Errorf("the indexer's id names the film, yet it was refused: %v", codes(d))
	}
	if d := one(t, ctx, remade, cand("Harbour.Light.1984.1080p.BluRay.x264-GRP", size(10))); refused(d) {
		t.Errorf("a name with the right year was refused: %v", codes(d))
	}
}

// TestARevisionBesideAQueuedRelease: the queue check judges a proper or
// repack beside a queued release as the import will over that release once
// it is the file: a repack only by the queued release's group, a proper by
// any.
func TestARevisionBesideAQueuedRelease(t *testing.T) {
	for _, c := range []struct {
		name, release string
		want          bool
	}{
		{"another group's repack", "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-OTHER", false},
		{"the queued group's own repack", "Northlight.2024.REPACK.1080p.WEB-DL.DDP5.1.H.264-GRP", true},
		{"another group's proper", "Northlight.2024.PROPER.1080p.WEB-DL.DDP5.1.H.264-OTHER", true},
	} {
		p, fs := defaultProfile(t, ProfileAny)
		ctx := &Context{Now: now, Profile: p, Definitions: defs(), Formats: fs,
			DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "rss", FreeSpace: -1}
		q := Queued{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-GRP", QualityID: quality.WEBDL1080p.ID, Revision: quality.Revision{Version: 1}, Group: "GRP", Progress: 0.4}
		ctx.InQueue = func(Item) *Queued { return &q }
		d := one(t, ctx, northlight, cand(c.release, size(6)))
		if d.Accepted() != c.want {
			t.Errorf("%s beside GRP's queued release: accepted %v, want %v: %v", c.name, d.Accepted(), c.want, messages(d))
		}
	}
}
