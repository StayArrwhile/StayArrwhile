package decision

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// defaultCtx builds a context for a v0.2.1 default profile with the
// default video formats (ids 101…) and their scores resolved.
func defaultCtx(t *testing.T, name string) *Context {
	t.Helper()
	fs := DefaultVideoFormats()
	ids := map[string]int{}
	for i := range fs {
		fs[i].ID = 101 + i
		if err := fs[i].Validate(); err != nil {
			t.Fatalf("format %s: %v", fs[i].Name, err)
		}
		ids[fs[i].Name] = fs[i].ID
	}
	profiles, scores := DefaultProfiles()
	for _, p := range profiles {
		if p.Name != name {
			continue
		}
		p.ID = 1
		for f, s := range scores[name] {
			id, ok := ids[f]
			if !ok {
				t.Fatalf("profile %s scores unknown format %q", name, f)
			}
			p.FormatScores[id] = s
		}
		return &Context{Now: now, Profile: p, Definitions: defs(), Formats: fs,
			DelayProfiles: []DelayProfile{DefaultDelayProfile()}, Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
	}
	t.Fatalf("no default profile %s", name)
	return nil
}

func TestDefaultProfilesShape(t *testing.T) {
	profiles, scores := DefaultProfiles()
	want := map[string]struct {
		cutoff     string
		minSeeders int
	}{
		ProfileHD1080p:      {"Bluray-1080p", 20},
		ProfileHDSpaceSaver: {"WEB 1080p", 20},
		ProfileUHD2160p:     {"Bluray-2160p", 20},
		ProfileBestQuality:  {"Remux-2160p", 20},
		ProfileAny:          {"Bluray-1080p", 5},
		ProfileTVHD1080p:    {"WEB 1080p", 20},
		ProfileTVSpaceSaver: {"WEB 1080p", 20},
		ProfileTVUHD2160p:   {"WEB 2160p", 20},
		ProfileAnime1080p:   {"Bluray-1080p", 10},
	}
	if len(profiles) != len(want) {
		t.Fatalf("%d default profiles, want %d", len(profiles), len(want))
	}
	names := map[string]bool{}
	for _, p := range profiles {
		w, ok := want[p.Name]
		if !ok {
			t.Errorf("unexpected default profile %s", p.Name)
			continue
		}
		names[p.Name] = true
		if got := p.CutoffName(); got != w.cutoff {
			t.Errorf("%s: cutoff %s, want %s", p.Name, got, w.cutoff)
		}
		if p.MinSeeders != w.minSeeders {
			t.Errorf("%s: min seeders %d, want %d", p.Name, p.MinSeeders, w.minSeeders)
		}
		if r, ok := p.Rank(p.Cutoff); r < 0 || !ok {
			// A group cutoff is checked through CutoffName above.
			if p.Cutoff < 1000 {
				t.Errorf("%s: cutoff %d isn't allowed", p.Name, p.Cutoff)
			}
		}
	}
	for n := range scores {
		if !names[n] {
			t.Errorf("scores for unknown profile %s", n)
		}
	}
	if !names[DefaultFilmProfile] || !names[DefaultSeriesProfile] {
		t.Error("the default film and series profiles must be in the set")
	}
}

func TestDefaultProfilesBehave(t *testing.T) {
	big := func(gb float64) func(*Candidate) { return size(gb) }
	seeded := torrent(80)
	cases := []struct {
		profile string
		title   string
		size    float64
		accept  bool
		format  string // a format the release must match
	}{
		{ProfileHD1080p, "Northlight.2024.1080p.BluRay.x264-SPARKS", 12, true, ""},
		{ProfileHD1080p, "Northlight.2024.1080p.HDTV.x264-KILLERS", 8, false, ""},
		{ProfileHD1080p, "Northlight.2024.720p.WEB-DL.DDP5.1.H.264-NTb", 4, false, ""},
		{ProfileHDSpaceSaver, "Northlight.2024.1080p.WEB-DL.DDP5.1.x265-FLUX", 3, true, FormatX265HD},
		{ProfileHDSpaceSaver, "Northlight.2024.1080p.BluRay.x264-SPARKS", 14, false, FormatOver10GB},
		{ProfileUHD2160p, "Northlight.2024.2160p.WEB-DL.DV.HDR.DDP5.1.H.265-FLUX", 18, true, FormatDV},
		{ProfileUHD2160p, "Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR", 58, false, FormatHDR},
		{ProfileBestQuality, "Northlight.2024.2160p.UHD.BluRay.REMUX.HDR.HEVC.TrueHD.Atmos.7.1-FraMeSToR", 58, true, FormatHDR},
		{ProfileBestQuality, "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb", 6, false, ""},
		{ProfileAny, "Northlight.2024.DVDRip.x264-RARBG", 1.4, true, ""},
		{ProfileTVHD1080p, "Northlight.2024.1080p.BluRay.x264-SPARKS", 12, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.profile+"/"+tc.title, func(t *testing.T) {
			ctx := defaultCtx(t, tc.profile)
			d := one(t, ctx, northlight, cand(tc.title, big(tc.size), seeded))
			if d.Accepted() != tc.accept {
				t.Errorf("accepted = %v, want %v (%v)", d.Accepted(), tc.accept, d.Rejections)
			}
			if tc.format != "" {
				found := false
				for _, f := range d.Formats {
					found = found || f.Name == tc.format
				}
				if !found {
					t.Errorf("want format %s, got %v", tc.format, d.Formats)
				}
			}
		})
	}
	// The x265 preference ranks a smaller HEVC encode first.
	ctx := defaultCtx(t, ProfileHDSpaceSaver)
	ds := Evaluate(ctx, northlight, []Candidate{
		cand("Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-NTb", size(6), seeded),
		cand("Northlight.2024.1080p.WEB-DL.DDP5.1.x265-FLUX", size(3), seeded),
	})
	if !ds[0].Recommended || ds[0].Candidate.Size != 3<<30 {
		t.Errorf("space saver should pick the x265 release first, got %s", ds[0].Candidate.Title)
	}
	// Twenty seeders are needed by default, so a 3-seed torrent waits.
	d := one(t, defaultCtx(t, ProfileHD1080p), northlight, cand("Northlight.2024.1080p.BluRay.x264-SPARKS", size(12), torrent(3)))
	if !d.Has(CodeMinSeeders) {
		t.Errorf("a 3-seed torrent passed HD-1080p: %v", d.Rejections)
	}
}

// TestAlteredFormatsAgreeWithParser: the default Upscaled and Interpolated
// formats read a name as the parser's flags do, line by line over the
// parser corpus's upscaled.jsonl (Interpolated for films, where the parser
// reads a frame rate).
func TestAlteredFormatsAgreeWithParser(t *testing.T) {
	formats := map[string]*CustomFormat{}
	fs := DefaultVideoFormats()
	for i := range fs {
		formats[fs[i].Name] = &fs[i]
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "parser", "upscaled.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var c struct {
			Title    string `json:"title"`
			Kind     string `json:"kind"`
			Expected struct {
				Upscaled     *bool `json:"upscaled"`
				Interpolated *bool `json:"interpolated"`
			} `json:"expected"`
		}
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			t.Fatal(err)
		}
		in := FormatInput{Title: c.Title, Parsed: ParseFor(Item{Kind: map[bool]string{true: "episode", false: "film"}[c.Kind == "tv"]}, c.Title)}
		if w := c.Expected.Upscaled; w != nil {
			n++
			if got := formats[FormatUpscaled].Matches(in); got != *w {
				t.Errorf("%s: Upscaled format %v, the parser says %v", c.Title, got, *w)
			}
		}
		if w := c.Expected.Interpolated; w != nil && c.Kind == "film" {
			n++
			if got := formats[FormatInterpolated].Matches(in); got != *w {
				t.Errorf("%s: Interpolated format %v, the parser says %v", c.Title, got, *w)
			}
		}
	}
	if n < 30 {
		t.Errorf("only %d names compared", n)
	}
}
