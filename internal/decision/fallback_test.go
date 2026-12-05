package decision

import (
	"slices"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// TestSuggestFallback: every default profile gets the rung below its own,
// two weeks and a quarter of its seeders; one that allows the bottom rung
// gets no lower quality.
func TestSuggestFallback(t *testing.T) {
	video, _ := DefaultProfiles()
	music, _ := DefaultMusicProfiles()
	want := map[string]struct {
		allow string
		seeds int
	}{
		ProfileHD1080p:      {"HDTV-720p WEBDL-720p WEBRip-720p Bluray-720p", 5},
		ProfileHDSpaceSaver: {"SDTV DVD WEBDL-480p WEBRip-480p Bluray-480p Bluray-576p", 5},
		ProfileUHD2160p:     {"HDTV-1080p WEBDL-1080p WEBRip-1080p Bluray-1080p", 5},
		ProfileBestQuality:  {"HDTV-1080p WEBDL-1080p WEBRip-1080p Bluray-1080p", 5},
		ProfileAny:          {"", 1},
		ProfileTVHD1080p:    {"HDTV-720p WEBDL-720p WEBRip-720p Bluray-720p", 5},
		ProfileTVSpaceSaver: {"SDTV DVD WEBDL-480p WEBRip-480p Bluray-480p Bluray-576p", 5},
		ProfileTVUHD2160p:   {"HDTV-1080p WEBDL-1080p WEBRip-1080p Bluray-1080p", 5},
		ProfileAnime1080p:   {"HDTV-720p WEBDL-720p WEBRip-720p Bluray-720p", 2},
		ProfileLossless:     {"MP3-320 MP3-VBR-V0 AAC-320", 0},
		ProfileLossless24:   {"MP3-320 MP3-VBR-V0 AAC-320", 0},
		ProfileLossy:        {"MP3-160 MP3-192 AAC-192", 0},
		ProfileAnyMusic:     {"", 0},
	}
	for _, p := range slices.Concat(video, music) {
		w, ok := want[p.Name]
		if !ok {
			t.Errorf("%s: no expectation; add one", p.Name)
			continue
		}
		f := SuggestFallback(p)
		names := []string{}
		for _, id := range f.Allow {
			q, _ := quality.ByID(id)
			names = append(names, q.Name)
		}
		if got := strings.Join(names, " "); got != w.allow {
			t.Errorf("%s: allow %q, want %q", p.Name, got, w.allow)
		}
		if f.MinSeeders != w.seeds || f.AfterDays != FallbackAfterDays || !f.Suggested {
			t.Errorf("%s: %+v, want %d seeders after %d days, suggested", p.Name, f, w.seeds, FallbackAfterDays)
		}
		for _, id := range f.Allow {
			if _, allowed := p.Rank(id); allowed {
				t.Errorf("%s: the fallback allows %d, which the profile already does", p.Name, id)
			}
		}
	}
}

// TestFallbackWords: what the cards and the title page say a fallback takes.
func TestFallbackWords(t *testing.T) {
	video, _ := DefaultProfiles()
	music, _ := DefaultMusicProfiles()
	want := map[string]string{
		ProfileHD1080p:      "720p, or 5+ seeders",
		ProfileHDSpaceSaver: "480p or 576p, or 5+ seeders",
		ProfileUHD2160p:     "1080p, or 5+ seeders",
		ProfileAny:          "1+ seeders",
		ProfileAnime1080p:   "720p, or 2+ seeders",
		ProfileLossless:     "MP3-320, MP3-VBR-V0 or AAC-320",
		ProfileAnyMusic:     "",
	}
	for _, p := range slices.Concat(video, music) {
		w, ok := want[p.Name]
		if !ok {
			continue
		}
		p.Fallback = SuggestFallback(p)
		if got := FallbackWords(p); got != w {
			t.Errorf("%s: %q, want %q", p.Name, got, w)
		}
	}
	p := profile("HD-1080p")
	p.MinSeeders = 20
	p.Fallback = Fallback{Allow: []int{quality.Bluray1080p.ID}, MinSeeders: 20}
	if got := FallbackWords(p); got != "" {
		t.Errorf("a fallback of what the profile allows anyway, at its own seeders: %q, want nothing", got)
	}
}
