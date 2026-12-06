package decision

import (
	"slices"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

func TestShownBytesMatchesTheWebApp(t *testing.T) {
	// The same numbers web/src/lib/format.ts's formatBytes gives.
	for n, want := range map[int64]string{
		0: "0 B", -5: "0 B", 999: "999 B", 1000: "1.0 KB", 999_999: "1000.0 KB", 1_000_000: "1.0 MB",
		42_390_678_232: "42.4 GB", 10 << 30: "10.7 GB", 1_000_000_000_000: "1.0 TB",
	} {
		if got := ShownBytes(n); got != want {
			t.Errorf("ShownBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

// A quality the profile doesn't take, at or past its cutoff, is never
// replaced by an upgrade (the cutoff is met), so it doesn't fit; below the
// cutoff the upgrade search replaces it, so it isn't flagged.
func TestFitAQualityBetweenTheCutoffAndTheBestTaken(t *testing.T) {
	p := Profile{Name: "Gaps", UpgradeAllowed: true, Cutoff: quality.HDTV1080p.ID, Language: "any",
		Items: Allow(DefaultLadder(), quality.HDTV720p.ID, quality.Bluray1080p.ID), FormatScores: map[int]int{}}
	ctx := &Context{Profile: p, Definitions: defs()}
	for _, c := range []struct {
		q    quality.Quality
		name string
		fits bool
	}{
		{quality.WEBDL720p, "Northlight.2024.720p.WEB-DL.H.264-GRP", true},    // below the cutoff: an upgrade replaces it
		{quality.WEBDL1080p, "Northlight.2024.1080p.WEB-DL.H.264-GRP", false}, // past the cutoff, not taken
		{quality.HDTV720p, "Northlight.2024.720p.HDTV.x264-GRP", true},        // taken
	} {
		ms := CheckFit(ctx, northlight, FileFacts{Title: c.name, QualityID: c.q.ID, Size: 2 << 30})
		if (len(ms) == 0) != c.fits {
			t.Errorf("%s: reasons %v, want fits %v", c.q.Name, ms, c.fits)
		}
		if !c.fits && (len(ms) != 1 || ms[0].Text != c.q.Name+", which Gaps doesn't take") {
			t.Errorf("%s: reasons %v", c.q.Name, ms)
		}
	}
}

// A file that doesn't fit is one the engine would turn down as a release of
// the same name and size today, for the same reason; and away from the
// margin's edges, a release the engine turns down for its size or score
// is a file that doesn't fit. So the check and a grab don't disagree, and a
// file the upgrade search takes fits.
func TestFitAgreesWithTheEngine(t *testing.T) {
	ctx := &Context{Now: now, Definitions: defs(), Settings: DefaultSettings(), Search: "auto", FreeSpace: -1}
	profiles, scores := DefaultProfiles()
	ctx.Formats = DefaultVideoFormats()
	ids := map[string]int{}
	for i := range ctx.Formats {
		ctx.Formats[i].ID = i + 1
		ids[ctx.Formats[i].Name] = i + 1
	}
	files := []struct {
		name string
		gb   float64
	}{
		{"Northlight.2024.1080p.BluRay.x264-SPARKS", 9}, {"Northlight.2024.1080p.BluRay.DTS-HD.MA.x264-GRP", 21.4},
		{"Northlight.2024.1080p.BluRay.x264-GRP", 60}, {"Northlight.2024.720p.WEB-DL.H.264-GRP", 3},
		{"Northlight.2024.2160p.WEB-DL.DDP5.1.HDR.H.265-FLUX", 18}, {"Northlight.2024.2160p.UHD.BluRay.REMUX.HEVC-GRP", 58},
		{"Northlight.2024.1080p.WEB-DL.x265-GRP", 4}, {"Northlight.2024.2160p.UHD.BluRay.x265-GRP", 120},
	}
	for _, pr := range profiles {
		pr.FormatScores = map[int]int{}
		for name, sc := range scores[pr.Name] {
			pr.FormatScores[ids[name]] = sc
		}
		ctx.Profile = pr
		for _, f := range files {
			size := int64(f.gb * (1 << 30))
			c := cand(f.name, size2(size))
			d := Score(ctx, northlight, c)
			ms := CheckFit(ctx, northlight, FileFacts{Title: f.name, QualityID: d.Quality.ID, Size: size})
			for _, m := range ms {
				if !d.Has(m.Code) {
					t.Errorf("%s · %s: the file has %q, but a release of it isn't refused for it (%v)", pr.Name, f.name, m.Text, codes(d))
				}
			}
			for _, code := range []string{CodeSizeTooLarge, CodeScoreBelowMin} {
				if d.Has(code) && !slices.ContainsFunc(ms, func(m Misfit) bool { return m.Code == code }) {
					t.Errorf("%s · %s: a release of it is refused for %s, but the file fits (%v)", pr.Name, f.name, code, ms)
				}
			}
		}
	}
}

func size2(n int64) func(*Candidate) { return func(c *Candidate) { c.Size = n } }
