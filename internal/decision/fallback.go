package decision

import (
	"fmt"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// FallbackAfterDays is how long a title waits for its profile's own
// qualities before the suggested fallback starts (F16).
const FallbackAfterDays = 14

// SuggestFallback is the fallback a profile gets until the owner sets one
// (F16): the rung below its lowest allowed one, two weeks, and a quarter of
// its torrent minimum. A video profile falls back one resolution (1080p to
// 720p, 2160p to 1080p; never to remuxes or discs); a lossless music profile
// to MP3-320, V0 and AAC-320; a lossy one to MP3-160, MP3-192 and AAC-192. A
// profile that already allows the bottom rung has nothing to fall back to.
// The suggestion follows the profile's edits, and Suggested says it is one.
func SuggestFallback(p Profile) Fallback {
	f := Fallback{Allow: []int{}, AfterDays: FallbackAfterDays, Suggested: true}
	if p.MinSeeders > 1 {
		f.MinSeeders = max(p.MinSeeders/4, 1)
	} else {
		f.MinSeeders = p.MinSeeders
	}
	inLadder := func(id int) bool {
		r, allowed := p.rank(id)
		return r >= 0 && !allowed
	}
	if p.Kind == "music" {
		lossless := true
		for _, it := range p.Items {
			for _, id := range it.Members() {
				if it.Allowed && quality.IsMusic(id) && !quality.MusicInfoOf(id).Lossless {
					lossless = false
				}
			}
		}
		want := []quality.Quality{quality.MP3_320, quality.MP3_VBR_V0, quality.AAC_320}
		if !lossless {
			want = []quality.Quality{quality.MP3_160, quality.MP3_192, quality.AAC_192}
		}
		for _, q := range want {
			if inLadder(q.ID) {
				f.Allow = append(f.Allow, q.ID)
			}
		}
		return f
	}
	// Video: the resolution below the lowest plain (not remux) quality the
	// profile allows. A profile whose lowest rung is a remux (Best Quality)
	// falls back to the plain qualities of that resolution instead.
	lowest, lowestPlain := 0, 0
	for _, it := range p.Items {
		if !it.Allowed {
			continue
		}
		for _, id := range it.Members() {
			q, ok := quality.ByID(id)
			if !ok || q.Resolution == 0 {
				continue
			}
			if lowest == 0 || q.Resolution < lowest {
				lowest = q.Resolution
			}
			if q.Modifier == quality.ModNone && (lowestPlain == 0 || q.Resolution < lowestPlain) {
				lowestPlain = q.Resolution
			}
		}
	}
	below := map[int][]int{2160: {1080}, 1080: {720}, 720: {576, 480}}[lowestPlain]
	if lowestPlain == 0 || lowest < lowestPlain {
		below = []int{lowest}
	}
	for _, q := range quality.All {
		if q.Modifier != quality.ModNone || q.Source == quality.SourceUnknown {
			continue // no remuxes, discs, screeners or cams
		}
		for _, res := range below {
			if q.Resolution == res && inLadder(q.ID) {
				f.Allow = append(f.Allow, q.ID)
			}
		}
	}
	return f
}

// FallbackWords says what a profile's fallback takes, the way the cards and
// the title page do: "720p", "1080p, or 5+ seeders", "MP3-320, MP3-VBR-V0 or
// AAC-320". It is "" when the fallback lowers nothing.
func FallbackWords(p Profile) string {
	f := p.Fallback
	parts := []string{}
	seen := map[string]bool{}
	for _, id := range f.Allow {
		if _, allowed := p.rank(id); allowed {
			continue
		}
		q, ok := quality.ByID(id)
		if !ok {
			continue
		}
		name := q.Name
		if q.Source != quality.SourceAudio && q.Resolution > 0 {
			name = fmt.Sprintf("%dp", q.Resolution)
		}
		if !seen[name] {
			seen[name] = true
			parts = append(parts, name)
		}
	}
	what := orList(parts)
	if f.MinSeeders > 0 && f.MinSeeders < p.MinSeeders {
		seeds := fmt.Sprintf("%d+ seeders", f.MinSeeders)
		if what == "" {
			return seeds
		}
		return what + ", or " + seeds
	}
	return what
}

// orList joins words: "a", "a or b", "a, b or c".
func orList(w []string) string {
	switch len(w) {
	case 0:
		return ""
	case 1:
		return w[0]
	}
	return strings.Join(w[:len(w)-1], ", ") + " or " + w[len(w)-1]
}
