package decision

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

var now = time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC)

func defs() map[int]QualityDefinition {
	m := map[int]QualityDefinition{}
	for _, d := range DefaultDefinitions() {
		m[d.QualityID] = d
	}
	return m
}

func profile(name string) Profile {
	for i, p := range FactoryProfilesV1() {
		if p.Name == name {
			p.ID = i + 1
			return p
		}
	}
	panic(name)
}

// trash-style formats used across scenarios.
func formats(t testing.TB) []CustomFormat {
	t.Helper()
	mk := func(id int, js string) CustomFormat {
		cf, err := ParseFormatJSON([]byte(js))
		if err != nil {
			t.Fatal(err)
		}
		cf.ID = id
		return cf
	}
	return []CustomFormat{
		mk(1, `{"name":"HDR","specifications":[{"name":"HDR","implementation":"ReleaseTitleSpecification","negate":false,"required":false,"fields":{"value":"\\bHDR(\\b|\\d)"}},{"name":"DV","implementation":"ReleaseTitleSpecification","negate":false,"required":false,"fields":{"value":"\\b(dv|dovi|dolby[ .]?v(ision)?)\\b"}}]}`),
		mk(2, `{"name":"TrueHD Atmos","specifications":[{"name":"TrueHD","implementation":"ReleaseTitleSpecification","negate":false,"required":true,"fields":{"value":"\\bTrue[ .-]?HD\\b"}},{"name":"Atmos","implementation":"ReleaseTitleSpecification","negate":false,"required":true,"fields":{"value":"\\bATMOS(\\b|\\d)"}}]}`),
		mk(3, `{"name":"x265 (HD)","specifications":[{"name":"x265","implementation":"ReleaseTitleSpecification","negate":false,"required":true,"fields":{"value":"[xh][ ._-]?265|\\bHEVC(\\b|\\d)"}},{"name":"Not 2160p","implementation":"ResolutionSpecification","negate":true,"required":true,"fields":{"value":2160}}]}`),
		mk(4, `{"name":"LQ","specifications":[{"name":"YTS","implementation":"ReleaseGroupSpecification","negate":false,"required":false,"fields":{"value":"^(YTS|YIFY)$"}},{"name":"NOGRP","implementation":"ReleaseGroupSpecification","negate":false,"required":false,"fields":{"value":"^NOGRP$"}}]}`),
		mk(5, `{"name":"Remux Tier 01","specifications":[{"name":"Remux","implementation":"QualityModifierSpecification","negate":false,"required":true,"fields":[{"name":"value","value":5}]},{"name":"FraMeSToR","implementation":"ReleaseGroupSpecification","negate":false,"required":false,"fields":[{"name":"value","value":"^(FraMeSToR|FGT)$"}]}]}`),
		mk(6, `{"name":"German DL","specifications":[{"name":"German","implementation":"LanguageSpecification","negate":false,"required":true,"fields":{"value":4}}]}`),
		mk(7, `{"name":"IMAX","specifications":[{"name":"IMAX","implementation":"EditionSpecification","negate":false,"required":false,"fields":{"value":"\\bIMAX\\b"}}]}`),
		mk(8, `{"name":"Freeleech","specifications":[{"name":"FL","implementation":"IndexerFlagSpecification","negate":false,"required":false,"fields":{"value":1}}]}`),
		mk(9, `{"name":"Big","specifications":[{"name":"over 40GB","implementation":"SizeSpecification","negate":false,"required":false,"fields":{"min":40,"max":0}}]}`),
	}
}

func ctxFor(t testing.TB, p Profile) *Context {
	p.FormatScores = map[int]int{1: 50, 2: 30, 3: -10000, 4: -100, 5: 20, 6: 0, 7: 15, 8: 5, 9: 1}
	return &Context{
		Now: now, Profile: p, Definitions: defs(), Formats: formats(t),
		DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "auto", FreeSpace: -1,
	}
}

var northlight = Item{Kind: "film", ID: 1, Title: "Northlight", Year: 2024, TMDbID: 812001, RuntimeMin: 112, OriginalLanguage: "english"}

func cand(title string, mods ...func(*Candidate)) Candidate {
	c := Candidate{
		GUID: title, Title: title, Indexer: "Harbour", IndexerID: 1, IndexerPriority: 25, Protocol: Usenet,
		Size: 20 << 30, PublishDate: now.Add(-48 * time.Hour),
	}
	for _, m := range mods {
		m(&c)
	}
	return c
}

func size(gb float64) func(*Candidate) { return func(c *Candidate) { c.Size = int64(gb * (1 << 30)) } }
func torrent(seeders int) func(*Candidate) {
	return func(c *Candidate) { c.Protocol, c.Seeders, c.Indexer, c.IndexerID = Torrent, seeders, "Lighthouse", 3 }
}

func one(t *testing.T, ctx *Context, it Item, c Candidate) Decision {
	t.Helper()
	ds := Evaluate(ctx, it, []Candidate{c})
	return ds[0]
}

func codes(d Decision) []string {
	out := []string{}
	for _, r := range d.Rejections {
		out = append(out, r.Code)
	}
	return out
}

// TestEverySpec covers every rejection in DECISION-ENGINE §5, each with
// its plain-English message.
func TestEverySpec(t *testing.T) {
	uhd := profile("UHD-2160p")
	hd := profile("HD-1080p")
	have := func(qid, score int) *ExistingFile {
		return &ExistingFile{QualityID: qid, Revision: quality.Revision{Version: 1}, CFScore: score, Languages: []string{"english"}}
	}
	cases := []struct {
		name      string
		prof      Profile
		item      func(Item) Item
		cand      Candidate
		ctx       func(*Context)
		want      string
		permanent bool
		message   string
	}{
		{name: "unknown item", prof: uhd, cand: cand("Southlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"), want: CodeUnknownItem, permanent: true,
			message: `Couldn't match "Southlight" (2024) to Northlight (2024)`},
		{name: "wrong year", prof: uhd, cand: cand("Northlight.1998.2160p.WEB-DL.DDP5.1.H.265-FLUX"), want: CodeUnknownItem, permanent: true,
			message: "Wrong year: 1998, the film is Northlight (2024)"},
		{name: "indexer id mismatch", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL-FLUX", func(c *Candidate) { c.TMDbID = 5 }), want: CodeUnknownItem, permanent: true,
			message: "The indexer says this is TMDB 5, not Northlight (TMDB 812001)"},
		{name: "quality not allowed", prof: uhd, cand: cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12)), want: CodeQualityNotAllowed, permanent: true,
			message: "Bluray-1080p isn't allowed in profile UHD-2160p"},
		{name: "cutoff met", prof: hd, item: func(i Item) Item { i.Existing = have(quality.Bluray1080p.ID, 0); return i },
			cand: cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12)), want: CodeCutoffMet, permanent: true,
			message: "Cutoff already met: you have Bluray-1080p; the cutoff is Bluray-1080p"},
		{name: "not an upgrade (lower)", prof: hd, item: func(i Item) Item { i.Existing = have(quality.WEBDL1080p.ID, 0); return i },
			cand: cand("Northlight.2024.1080p.HDTV.x264-KILLERS", size(8)), want: CodeNotUpgrade, permanent: true,
			message: "Not an upgrade: HDTV-1080p is lower than your WEBDL-1080p"},
		{name: "upgrades off", prof: func() Profile { p := hd; p.UpgradeAllowed = false; return p }(), item: func(i Item) Item { i.Existing = have(quality.WEBDL1080p.ID, 0); return i },
			cand: cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12)), want: CodeNotUpgrade, permanent: true,
			message: "You already have WEBDL-1080p and upgrades are off in profile HD-1080p"},
		{name: "too small", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(1)), want: CodeSizeTooSmall, permanent: true,
			message: "Too small: 1.0 GB is under the 3.8 GB minimum for WEBDL-2160p on a 112-minute film"},
		{name: "too large", prof: hd, cand: cand("Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb", size(60)), want: CodeSizeTooLarge, permanent: true,
			message: "Too large: 60.0 GB is over the 43.8 GB limit for WEBDL-1080p on a 112-minute film"},
		{name: "size unknown", prof: hd, cand: cand("Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb", size(0)), want: CodeSizeUnknown, permanent: true,
			message: "Size unknown: Harbour gave no size that could be read, so it can't be checked against the size limits for WEBDL-1080p and Big; you can still grab it by hand from the release list"},
		{name: "score below minimum", prof: func() Profile { p := uhd; p.MinFormatScore = 10; return p }(), cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"),
			want: CodeScoreBelowMin, permanent: true, message: "Custom format score 0 is below the profile minimum of 10"},
		{name: "required format missing", prof: func() Profile { p := uhd; p.RequiredFormats = []int{1}; return p }(), cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"),
			want: CodeRequiredFormat, permanent: true, message: "Missing required custom format: HDR"},
		{name: "wrong language", prof: uhd, cand: cand("Northlight.2024.German.2160p.WEB-DL.DDP5.1.H.265-WvF"), want: CodeWrongLanguage, permanent: true,
			message: "Wrong language: German, profile wants English"},
		{name: "blocklisted", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"),
			ctx: func(c *Context) {
				c.Blocklisted = func(Candidate) *Blocked { return &Blocked{At: now.Add(-8 * 24 * time.Hour), Reason: "import failed"} }
			}, want: CodeBlocklisted, permanent: true, message: "Blocklisted on 12 Nov: import failed"},
		{name: "sample", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX.sample"), want: CodeSample, permanent: true,
			message: "This is a sample, not the full release"},
		{name: "passworded", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265.Passworded-FLUX"), want: CodePassworded, permanent: true,
			message: "The release is password-protected"},
		{name: "hardcoded subs", prof: uhd, cand: cand("Northlight.2024.2160p.KORSUBBED.WEB-DL.H.265-FLUX"), want: CodeHardcodedSubs, permanent: true,
			message: "Has subtitles burned into the picture, which your settings block"},
		{name: "season pack", prof: profile("HD-1080p"), item: func(Item) Item {
			return Item{Kind: "episode", Title: "Undertow", Season: 2, Episodes: []int{5}, EpisodeIDs: []int64{105}, Label: "S02E05", OriginalLanguage: "english"}
		}, cand: cand("Undertow.S02.1080p.WEB-DL.DDP5.1.H.264-NTb"), want: CodeSeasonPack, permanent: true,
			message: "Season 2 pack, but only single episodes are wanted"},
		{name: "wrong edition", prof: uhd, item: func(i Item) Item { i.WantedEdition = "Director's Cut"; return i },
			cand: cand("Northlight.2024.IMAX.2160p.WEB-DL.DDP5.1.H.265-FLUX"), want: CodeWrongEdition, permanent: true,
			message: "Wrong edition: IMAX, wanted Director's Cut"},
		{name: "discography pack", prof: musicProfile(ProfileLossless), item: func(Item) Item { return glassWeather },
			cand: cand("The Northern Arc - Discography (2014-2024) [FLAC]", size(3)), want: CodeDiscography, permanent: true,
			message: "A discography pack, not this album; discography packs are turned off"},
		{name: "ambiguous reissue", prof: musicProfile(ProfileLossless), item: func(Item) Item {
			al := glassWeather
			al.SameTitleYears = []int{2024}
			return al
		}, cand: cand("The Northern Arc - Glass Weather (2031 Remaster) [FLAC]", size(1)), want: CodeAmbiguousItem, permanent: true,
			message: "Released 2031, and The Northern Arc has 2 albums called Glass Weather (2022, 2024): can't tell which this is. Override takes it for this one"},

		{name: "already in queue", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"),
			ctx: func(c *Context) {
				c.InQueue = func(Item) *Queued {
					return &Queued{Title: "Northlight.2024.2160p.BluRay.x265-SWTYBLZ", QualityID: quality.Bluray2160p.ID, Progress: 0.18, Revision: quality.Revision{Version: 1}}
				}
			}, want: CodeInQueue, message: "Already downloading Northlight.2024.2160p.BluRay.x265-SWTYBLZ (18%)"},
		{name: "delay pending", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", func(c *Candidate) { c.PublishDate = now.Add(-10 * time.Minute) }),
			ctx: func(c *Context) {
				c.DelayProfiles = []DelayProfile{{Order: 1, PreferredProtocol: Usenet, UsenetDelay: Minutes(60), TorrentDelay: Minutes(60)}}
			}, want: CodeDelayPending, message: "Waiting for the delay profile until 11:48 Fri 20 Nov in case a better release turns up"},
		{name: "indexer unavailable", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"),
			ctx: func(c *Context) {
				c.IndexerUnavailable = func(int) string { return "Indexer Breakwater is rate-limited until 14:20" }
			}, want: CodeIndexerUnavailable, message: "Indexer Breakwater is rate-limited until 14:20"},
		{name: "retention", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", func(c *Candidate) { c.PublishDate = now.Add(-4000 * 24 * time.Hour) }),
			ctx: func(c *Context) { c.Settings.RetentionDays = 3000 }, want: CodeRetention,
			message: "Posted 4000 days ago, past your 3000-day Usenet retention"},
		{name: "min seeders", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", torrent(0)), want: CodeMinSeeders,
			message: "Only 0 seeders; needs at least 1"},
		{name: "not available yet", prof: uhd, item: func(i Item) Item { i.AvailableFrom = time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC); return i },
			cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"), want: CodeNotAvailable,
			message: "Not available yet: counts as released from Tue 24 Nov 2026"},
		{name: "free space", prof: uhd, cand: cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"),
			ctx: func(c *Context) { c.FreeSpace = 110 << 30; c.Location = "/media" }, want: CodeFreeSpace,
			message: "Only 90.0 GB would be left on /media; the floor is 100.0 GB"},
		{name: "upgrades paused", prof: hd, item: func(i Item) Item { i.Existing = have(quality.WEBDL1080p.ID, 0); return i },
			cand:    cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12)),
			ctx:     func(c *Context) { c.Disk = DiskStage{PauseUpgrades: true, Why: "180 GB free on /media, under 200 GB"} },
			want:    CodeUpgradesPaused,
			message: "Upgrades are paused while the disk fills up (180 GB free on /media, under 200 GB); titles with no file are still grabbed"},
		{name: "lower than the file, replacing it", prof: profile("Any"),
			item: func(i Item) Item { i.Existing = have(quality.WEBDL2160p.ID, 0); i.Existing.Size = 40 << 30; return i },
			cand: cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(9)),
			ctx:  func(c *Context) { c.Replace = &Replace{MinResolution: 2160} }, want: CodeLowerThanFile, permanent: true,
			message: "1080p is lower than your file's 2160p: allow a lower quality to take it"},
		{name: "no room to spare, replacing a file", prof: hd,
			item: func(i Item) Item { i.Existing = have(quality.Bluray1080p.ID, 0); i.Existing.Size = 60 << 30; return i },
			cand: cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(42.5)),
			ctx:  func(c *Context) { c.Replace = &Replace{MinResolution: 1080} }, want: CodeNoSpare, permanent: true,
			message: "45.6 GB is within 5% of the 47.0 GB limit for Bluray-1080p: a copy that close could land over it"},
		{name: "min seeders, the fallback's floor", prof: func() Profile { p := hd; p.MinSeeders = 20; p.Fallback.MinSeeders = 5; return p }(),
			cand: cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12), torrent(3)),
			ctx:  func(c *Context) { c.FallbackOn = true }, want: CodeMinSeeders,
			message: "Only 3 seeders; even profile HD-1080p's fallback needs at least 5"},
	}
	covered := map[string]bool{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := ctxFor(t, tc.prof)
			if tc.ctx != nil {
				tc.ctx(ctx)
			}
			it := northlight
			if tc.item != nil {
				it = tc.item(it)
			}
			d := one(t, ctx, it, tc.cand)
			var got *Rejection
			for i := range d.Rejections {
				if d.Rejections[i].Code == tc.want {
					got = &d.Rejections[i]
				}
			}
			if got == nil {
				t.Fatalf("want rejection %s, got %v", tc.want, d.Rejections)
			}
			if len(d.Rejections) != 1 {
				t.Errorf("want only %s, got %v", tc.want, codes(d))
			}
			if got.Permanent != tc.permanent {
				t.Errorf("permanent = %v, want %v", got.Permanent, tc.permanent)
			}
			if got.Message != tc.message {
				t.Errorf("message:\n got %q\nwant %q", got.Message, tc.message)
			}
			if tc.permanent && d.TemporarilyRejected() {
				t.Error("a permanent rejection must not count as temporary")
			}
		})
		covered[tc.want] = true
	}
	for _, c := range SpecCodes() {
		if !covered[c] {
			t.Errorf("no scenario covers %s", c)
		}
	}
}

func TestAcceptedCleanRelease(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	d := one(t, ctx, northlight, cand("Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR", size(58)))
	if !d.Accepted() {
		t.Fatalf("rejected: %v", d.Rejections)
	}
	if d.Quality.Name != "Remux-2160p" {
		t.Errorf("quality %s", d.Quality.Name)
	}
	// HDR 50 + TrueHD Atmos 30 + Remux Tier 01 20 + Big 1; x265 (HD) must not match at 2160p.
	if d.Score != 101 {
		t.Errorf("score %d, formats %v", d.Score, d.Formats)
	}
	if !d.Recommended {
		t.Error("the only accepted release should be recommended")
	}
}

func TestCustomFormatMatchRule(t *testing.T) {
	fs := formats(t)
	get := func(name string) CustomFormat {
		for _, f := range fs {
			if f.Name == name {
				return f
			}
		}
		t.Fatal(name)
		return CustomFormat{}
	}
	in := func(title string) FormatInput {
		d := Score(ctxFor(t, profile("Any")), northlight, Candidate{Title: title, Size: 10 << 30})
		return FormatInput{Title: title, Parsed: d.Parsed, Quality: d.Quality, Languages: d.Languages, Size: 10 << 30}
	}
	atmos := get("TrueHD Atmos")
	if atmos.Matches(in("Northlight.2024.1080p.BluRay.TrueHD.7.1-FGT")) {
		t.Error("both specs are required: TrueHD alone must not match")
	}
	if !atmos.Matches(in("Northlight.2024.1080p.BluRay.TrueHD.Atmos.7.1-FGT")) {
		t.Error("TrueHD + Atmos should match")
	}
	x265 := get("x265 (HD)")
	if !x265.Matches(in("Northlight.2024.1080p.BluRay.x265-FGT")) {
		t.Error("x265 at 1080p should match")
	}
	if x265.Matches(in("Northlight.2024.2160p.BluRay.x265-FGT")) {
		t.Error("negated resolution: x265 at 2160p must not match")
	}
	lq := get("LQ")
	if !lq.Matches(in("Northlight.2024.1080p.WEBRip.x264-YTS")) || lq.Matches(in("Northlight.2024.1080p.WEBRip.x264-FLUX")) {
		t.Error("one non-required spec in the group is enough; none is not")
	}
}

func TestUpgradeAndCutoff(t *testing.T) {
	hd := profile("HD-1080p")
	hd.CutoffFormatScore = 100
	hd.MinUpgradeFormatScore = 10
	type tc struct {
		name     string
		existing ExistingFile
		title    string
		upgrade  bool
		code     string
	}
	rev1 := quality.Revision{Version: 1}
	cases := []tc{
		{"higher quality, below cutoff", ExistingFile{QualityID: quality.WEBDL1080p.ID, Revision: rev1}, "Northlight.2024.1080p.BluRay.x264-SPARKS", true, ""},
		{"same quality, score +50 below score cutoff", ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: rev1, CFScore: 0}, "Northlight.2024.1080p.BluRay.HDR.x264-SPARKS", true, ""},
		{"same quality, score +5 is under the minimum step", ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: rev1, CFScore: 45}, "Northlight.2024.1080p.BluRay.HDR.x264-SPARKS", false, CodeNotUpgrade},
		{"same quality and score", ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: rev1, CFScore: 50}, "Northlight.2024.1080p.BluRay.HDR.x264-SPARKS", false, CodeNotUpgrade},
		{"proper of the same quality", ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: rev1, CFScore: 0}, "Northlight.2024.PROPER.1080p.BluRay.x264-SPARKS", true, ""},
		{"lower revision", ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: quality.Revision{Version: 2}}, "Northlight.2024.1080p.BluRay.HDR.x264-SPARKS", false, CodeNotUpgrade},
		{"quality + score cutoff met", ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: rev1, CFScore: 100}, "Northlight.2024.1080p.BluRay.HDR.TrueHD.Atmos.x264-SPARKS", false, CodeCutoffMet},
		{"quality cutoff met but score not: higher score same quality upgrades", ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: rev1, CFScore: 50}, "Northlight.2024.1080p.BluRay.HDR.TrueHD.Atmos.x264-SPARKS", true, ""},
		{"lower quality never upgrades", ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: rev1, CFScore: 0}, "Northlight.2024.1080p.WEB-DL.HDR.TrueHD.Atmos.H.264-NTb", false, CodeNotUpgrade},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := ctxFor(t, hd)
			ctx.Profile.CutoffFormatScore, ctx.Profile.MinUpgradeFormatScore = 100, 10
			it := northlight
			e := c.existing
			it.Existing = &e
			d := one(t, ctx, it, cand(c.title, size(12)))
			if c.upgrade && !d.Accepted() {
				t.Fatalf("want upgrade, got %v", d.Rejections)
			}
			if !c.upgrade && !d.Has(c.code) {
				t.Fatalf("want %s, got %v", c.code, d.Rejections)
			}
		})
	}
	// Propers off: same quality proper is not an upgrade.
	ctx := ctxFor(t, hd)
	ctx.Settings.PropersAndRepacks = PropersDoNotUpgrade
	it := northlight
	it.Existing = &ExistingFile{QualityID: quality.Bluray1080p.ID, Revision: rev1}
	if d := one(t, ctx, it, cand("Northlight.2024.PROPER.1080p.BluRay.x264-SPARKS", size(12))); !d.Has(CodeNotUpgrade) {
		t.Errorf("propers disabled: want not_upgrade, got %v", d.Rejections)
	}
}

func TestRanking(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	cands := []Candidate{
		cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(18)),
		cand("Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR", size(58)),
		cand("Northlight.2024.2160p.BluRay.x265.HDR.TrueHD.Atmos-SWTYBLZ", size(31)),
		cand("Northlight.2024.2160p.BluRay.x265.HDR-ABC", size(30), torrent(80)),
		cand("Northlight.2024.2160p.BluRay.x265.HDR-ABC", size(30), torrent(3), func(c *Candidate) { c.GUID = "few" }),
		cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12)),
		cand("Northlight.2024.2160p.WEB-DL.H.265-FLUX", size(18), torrent(0), func(c *Candidate) { c.GUID = "dead" }),
	}
	ds := Evaluate(ctx, northlight, cands)
	got := []string{}
	for _, d := range ds {
		got = append(got, d.Candidate.GUID)
	}
	want := []string{
		cands[1].GUID, // Remux-2160p (best quality)
		cands[2].GUID, // Bluray-2160p, score 80
		cands[3].GUID, // Bluray-2160p, score 50, 80 seeders
		"few",         // same, 3 seeders
		cands[0].GUID, // WEB 2160p
		"dead",        // temporary rejection (no seeders)
		cands[5].GUID, // permanent rejection (1080p not allowed)
	}
	if !slices.Equal(got, want) {
		t.Errorf("order:\n got %v\nwant %v", got, want)
	}
	if !ds[0].Recommended || ds[1].Recommended {
		t.Error("only the best accepted release is recommended")
	}
	best, ok := Best(ds)
	if !ok || best.Candidate.GUID != cands[1].GUID {
		t.Errorf("best = %v", best.Candidate.GUID)
	}
}

func TestPreferredProtocolAndPriority(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	ctx.DelayProfiles = []DelayProfile{{Order: 1, PreferredProtocol: Torrent}}
	nzb := cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(18))
	tor := cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(18), torrent(50), func(c *Candidate) { c.GUID = "tor" })
	if ds := Evaluate(ctx, northlight, []Candidate{nzb, tor}); ds[0].Candidate.GUID != "tor" {
		t.Error("preferred protocol should win a tie")
	}
	hi := cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX", size(18), func(c *Candidate) { c.GUID, c.IndexerPriority = "hi", 10 })
	ctx.DelayProfiles = []DelayProfile{DefaultDelayProfile()}
	if ds := Evaluate(ctx, northlight, []Candidate{nzb, hi}); ds[0].Candidate.GUID != "hi" {
		t.Error("lower indexer priority number should win a tie")
	}
}

func TestDelayBypass(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	young := func(title string) Candidate {
		return cand(title, size(40), func(c *Candidate) { c.PublishDate = now.Add(-5 * time.Minute) })
	}
	ctx.DelayProfiles = []DelayProfile{{Order: 1, PreferredProtocol: Usenet, UsenetDelay: Minutes(120), BypassIfHighestQuality: true}}
	if d := one(t, ctx, northlight, young("Northlight.2024.2160p.UHD.BluRay.REMUX.HEVC-FGT")); !d.Accepted() {
		t.Errorf("highest allowed quality bypasses the delay: %v", d.Rejections)
	}
	if d := one(t, ctx, northlight, young("Northlight.2024.2160p.WEB-DL.H.265-FLUX")); !d.Has(CodeDelayPending) || d.PendingUntil.IsZero() {
		t.Errorf("WEB 2160p should wait: %v", d.Rejections)
	}
	ctx.DelayProfiles[0].BypassIfScoreAbove = 50
	if d := one(t, ctx, northlight, young("Northlight.2024.2160p.WEB-DL.HDR.H.265-FLUX")); !d.Accepted() {
		t.Errorf("score 50 bypasses: %v", d.Rejections)
	}
	ctx.Search = "manual"
	if d := one(t, ctx, northlight, young("Northlight.2024.2160p.WEB-DL.H.265-FLUX")); !d.Accepted() {
		t.Errorf("manual search ignores delay: %v", d.Rejections)
	}
	// Tags pick the tagged profile.
	tagged := DelayProfile{Order: 1, Tags: []int{7}, TorrentDelay: Minutes(30)}
	def := DefaultDelayProfile()
	if p := DelayProfileFor([]DelayProfile{def, tagged}, []int{7}); p == nil || p.Order != 1 {
		t.Error("tagged profile should apply")
	}
	if p := DelayProfileFor([]DelayProfile{def, tagged}, nil); p == nil || len(p.Tags) != 0 {
		t.Error("untagged item gets the default")
	}
}

func TestOriginalLanguageAssumed(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	d := one(t, ctx, northlight, cand("Northlight.2024.2160p.WEB-DL.DDP5.1.H.265-FLUX"))
	if !slices.Equal(d.Languages, []string{"english"}) {
		t.Errorf("languages %v", d.Languages)
	}
	// A German DL release carries German and the original language
	// (Radarr's rule); "original" resolves to the film's.
	d = one(t, ctx, northlight, cand("Northlight.2024.German.DL.2160p.WEB-DL.DDP5.1.H.265-WeTeam"))
	if !slices.Equal(d.Languages, []string{"german", "english"}) {
		t.Errorf("German DL languages %v", d.Languages)
	}
	if !d.Accepted() {
		t.Errorf("German DL should satisfy an English profile: %v", d.Rejections)
	}
}

func TestPreviewSharesEngineScore(t *testing.T) {
	ctx := ctxFor(t, profile("UHD-2160p"))
	title := "Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR"
	pv := MakePreview(ctx, title)
	d := one(t, ctx, northlight, cand(title, size(58)))
	// Size-based formats differ (the preview has no size); compare without them.
	sizeless := 0
	for _, f := range d.Formats {
		if f.Name != "Big" {
			sizeless += f.Score
		}
	}
	if pv.Score != sizeless {
		t.Errorf("preview score %d, engine %d", pv.Score, sizeless)
	}
	if pv.Verdict != "accept" || pv.Quality != "Remux-2160p" {
		t.Errorf("verdict %s %s", pv.Verdict, pv.Quality)
	}
	var hdr Token
	for _, tk := range pv.Tokens {
		if tk.Text == "HDR" {
			hdr = tk
		}
	}
	if len(hdr.Formats) != 1 || hdr.Formats[0].Name != "HDR" || hdr.Kind != "hdr" {
		t.Errorf("HDR token: %+v", hdr)
	}
	rej := MakePreview(ctx, "Northlight.2024.1080p.BluRay.x264-YTS")
	if rej.Verdict != "reject" || !strings.Contains(rej.Headline, "isn't allowed") {
		t.Errorf("preview reject: %+v", rej)
	}
}

func TestTrashJSONFiles(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "trash", "*.json"))
	if len(files) == 0 {
		t.Skip("no TRaSH samples")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseFormatJSON(b); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
}
