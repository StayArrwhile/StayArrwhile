package decision

import (
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

func musicProfile(name string) Profile {
	ps, scores := DefaultMusicProfiles()
	fs := DefaultMusicFormats()
	for i, p := range ps {
		if p.Name != name {
			continue
		}
		p.ID = 100 + i
		p.FormatScores = map[int]int{}
		for j, f := range fs {
			if sc, ok := scores[name][f.Name]; ok {
				p.FormatScores[j+1] = sc
			}
		}
		return p
	}
	panic(name)
}

func musicFormats() []CustomFormat {
	fs := DefaultMusicFormats()
	for i := range fs {
		fs[i].ID = i + 1
	}
	return fs
}

func musicDefs() map[int]QualityDefinition {
	m := map[int]QualityDefinition{}
	for _, d := range DefaultMusicDefinitions() {
		m[d.QualityID] = d
	}
	return m
}

var glassWeather = Item{Kind: "album", ID: 4, Title: "Glass Weather", Artist: "The Northern Arc", Year: 2022, RuntimeMin: 39, TrackCount: 8}

func musicCtx(p Profile) *Context {
	return &Context{Now: now, Profile: p, Definitions: musicDefs(), Formats: musicFormats(),
		DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
}

func mb(n float64) func(*Candidate) { return func(c *Candidate) { c.Size = int64(n * (1 << 20)) } }

func TestAlbumIdentity(t *testing.T) {
	ctx := musicCtx(musicProfile(ProfileLossless))
	cases := []struct {
		title, want string
	}{
		{"The Northern Arc - Glass Weather (2022) [FLAC]", ""},
		{"The_Northern_Arc-Glass_Weather-WEB-FLAC-2022-GRP", ""},
		{"Northern Arc - Glass Weather (Deluxe Edition) (2022) [FLAC]", ""},
		{"The Northern Arc - Tidewater (2020) [FLAC]", `Couldn't match "Tidewater" to the album Glass Weather`},
		{"Brightwater - Glass Weather (2022) [FLAC]", `Couldn't match artist "Brightwater" to The Northern Arc`},
		{"Glass Weather FLAC", "Couldn't read an artist and album from this release name"},
	}
	for _, tc := range cases {
		d := one(t, ctx, glassWeather, cand(tc.title, mb(250)))
		got := ""
		for _, r := range d.Rejections {
			if r.Code == CodeUnknownItem {
				got = r.Message
			}
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q (all: %v)", tc.title, got, tc.want, d.Rejections)
		}
	}
}

func TestAlbumRankingAndFormats(t *testing.T) {
	ctx := musicCtx(musicProfile(ProfileLossless24))
	ds := Evaluate(ctx, glassWeather, []Candidate{
		cand("The Northern Arc - Glass Weather (2022) [MP3 320]", mb(90)),
		cand("The Northern Arc - Glass Weather (2022) [FLAC] [CD]", mb(260)),
		cand("The Northern Arc - Glass Weather (2022) [FLAC 24-96] [WEB]", mb(900)),
		cand("The Northern Arc - Glass Weather (2022) [FLAC 24-96] [Vinyl]", mb(950)),
	})
	if !ds[0].Recommended || ds[0].Candidate.Title != "The Northern Arc - Glass Weather (2022) [FLAC 24-96] [WEB]" {
		t.Fatalf("best = %q (%v)", ds[0].Candidate.Title, ds[0].Rejections)
	}
	// 24-bit 50 + 96 kHz 25 + WEB 10.
	if ds[0].Score != 85 {
		t.Errorf("score %d, formats %v", ds[0].Score, ds[0].Formats)
	}
	if ds[1].Candidate.Title != "The Northern Arc - Glass Weather (2022) [FLAC 24-96] [Vinyl]" || ds[1].Score != 25 {
		t.Errorf("second = %q score %d", ds[1].Candidate.Title, ds[1].Score)
	}
	last := ds[len(ds)-1]
	if !last.Has(CodeQualityNotAllowed) || last.Rejections[0].Message != "MP3-320 isn't allowed in profile Lossless 24-bit" {
		t.Errorf("mp3: %v", last.Rejections)
	}
}

func TestAlbumSizeLimitsAndUpgrade(t *testing.T) {
	ctx := musicCtx(musicProfile(ProfileLossless))
	// 39 minutes of FLAC: at least 78 MB.
	d := one(t, ctx, glassWeather, cand("The Northern Arc - Glass Weather (2022) [FLAC]", mb(20)))
	if !d.Has(CodeSizeTooSmall) || d.Rejections[0].Message != "Too small: 20.0 MB is under the 78.0 MB minimum for FLAC on a 39-minute album" {
		t.Errorf("small: %v", d.Rejections)
	}
	tide := glassWeather
	tide.Title = "Tidewater"
	tide.Existing = &ExistingFile{QualityID: quality.MP3_320.ID, Revision: quality.Revision{Version: 1}}
	d = one(t, ctx, tide, cand("The Northern Arc - Tidewater (2020) [FLAC]", mb(250)))
	if !d.Accepted() {
		t.Errorf("FLAC over MP3-320 should be an upgrade: %v", d.Rejections)
	}
	tide.Existing = &ExistingFile{QualityID: quality.FLAC.ID, Revision: quality.Revision{Version: 1}}
	d = one(t, ctx, tide, cand("The Northern Arc - Tidewater (2020) [FLAC]", mb(250)))
	if !d.Has(CodeCutoffMet) {
		t.Errorf("FLAC over FLAC: %v", d.Rejections)
	}
}

func TestAlbumAvailability(t *testing.T) {
	ctx := musicCtx(musicProfile(ProfileLossless))
	night := Item{Kind: "album", ID: 6, Title: "Nightswimmer", Artist: "The Northern Arc", Year: 2026, RuntimeMin: 38,
		AvailableFrom: time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)}
	d := one(t, ctx, night, cand("The Northern Arc - Nightswimmer (2026) [FLAC]", mb(250)))
	if !d.Has(CodeNotAvailable) || !d.TemporarilyRejected() {
		t.Errorf("before release: %v", d.Rejections)
	}
	ctx.Now = time.Date(2026, 11, 25, 0, 5, 0, 0, time.UTC)
	if d := one(t, ctx, night, cand("The Northern Arc - Nightswimmer (2026) [FLAC]", mb(250))); !d.Accepted() {
		t.Errorf("on release day: %v", d.Rejections)
	}
}

func TestDiscographyAllowed(t *testing.T) {
	ctx := musicCtx(musicProfile(ProfileLossless))
	it := glassWeather
	it.AllowDiscography = true
	d := one(t, ctx, it, cand("The Northern Arc - Discography (2014-2024) [FLAC]", mb(2000)))
	if d.Has(CodeDiscography) {
		t.Errorf("allowed discography still rejected: %v", d.Rejections)
	}
}

func TestMusicFormatSpecs(t *testing.T) {
	in := func(title string) FormatInput {
		p := parser.ParseMusic(title)
		return FormatInput{Title: title, Parsed: p, Quality: p.Quality.Quality}
	}
	fs := musicFormats()
	match := func(name, title string) bool {
		for i := range fs {
			if fs[i].Name == name {
				return fs[i].Matches(in(title))
			}
		}
		t.Fatalf("no format %s", name)
		return false
	}
	if !match(FormatHiRes24, "A - B (2020) [FLAC 24-96]") || match(FormatHiRes24, "A - B (2020) [FLAC]") {
		t.Error("24-bit format")
	}
	if !match(FormatHiResRate, "A - B (2020) [FLAC 24-96]") || match(FormatHiResRate, "A - B (2020) [FLAC 24-48]") {
		t.Error("sample-rate format")
	}
	if !match(FormatVinyl, "A - B (2020) [FLAC] [Vinyl]") || !match(FormatWEB, "A-B-WEB-FLAC-2020-GRP") || !match(FormatCD, "A-B-CD-FLAC-2020-GRP") {
		t.Error("source formats")
	}
	bad := CustomFormat{Name: "x", Specs: []FormatSpec{{Name: "x", Implementation: SpecAudioSource, Value: "radio"}}}
	if bad.Validate() == nil {
		t.Error("an unknown source must not validate")
	}
}

func TestMusicFormatLabel(t *testing.T) {
	for _, c := range []struct {
		q         quality.Quality
		depth, hz int
		want      string
	}{
		{quality.FLAC24, 24, 96000, "FLAC 24/96"}, {quality.FLAC, 16, 44100, "FLAC 16/44"}, {quality.FLAC, 0, 0, "FLAC 16/44"},
		{quality.MP3_320, 0, 44100, "MP3 320"}, {quality.MP3_VBR_V0, 0, 0, "MP3 V0"},
	} {
		if got := MusicFormatLabel(c.q, c.depth, c.hz); got != c.want {
			t.Errorf("%s: %q, want %q", c.q.Name, got, c.want)
		}
	}
}

// TestAlbumIdentityOwnerExample is field-notes item 15: the owner's real
// name from The Pirate Bay, as it arrives (HTML entities), as decoded, and
// with the uploader's genre word after the album ("… Pop (2025)").
func TestAlbumIdentityOwnerExample(t *testing.T) {
	ctx := musicCtx(musicProfile(ProfileAnyMusic))
	mbf := Item{Kind: "album", ID: 9, Title: "Man’s Best Friend", Artist: "Sabrina Carpenter", Year: 2025, RuntimeMin: 38, TrackCount: 12}
	cases := []struct {
		title, want string
	}{
		{"Sabrina Carpenter &ndash; Man&rsquo;s Best Friend Pop (2025) 320_kbps Beats⭐", ""},
		{"Sabrina Carpenter – Man’s Best Friend Pop (2025) 320_kbps Beats⭐", ""},
		{"Sabrina Carpenter - Man's Best Friend (2025) Mp3 320kbps [PMEDIA] ⭐️", ""},
		{"Sabrina Carpenter — Man’s Best Friend Hip-Hop (2025) [FLAC]", ""},
		// A genre word is only skipped at the end: a different album still fails.
		{"Sabrina Carpenter – Short n' Sweet Pop (2024) 320_kbps Beats⭐", `Couldn't match "Short n' Sweet Pop" to the album Man’s Best Friend`},
	}
	for _, tc := range cases {
		d := one(t, ctx, mbf, cand(tc.title, mb(90)))
		got := ""
		for _, r := range d.Rejections {
			if r.Code == CodeUnknownItem {
				got = r.Message
			}
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q (all: %v)", tc.title, got, tc.want, d.Rejections)
		}
	}
	// An album whose real title ends in a genre word still matches as is.
	if !AlbumMatches("Pure Pop", "Pure Pop", nil) || AlbumMatches("Pure", "Pure Pop", nil) {
		t.Error("genre words must not change exact matches")
	}
}
