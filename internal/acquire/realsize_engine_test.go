package acquire

import (
	"fmt"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// The size check judges a download as the release it is: it holds it to
// the size limit the engine itself applies at the real size. It judged it
// as a file in place, which isn't held to a size limit when the title's
// runtime isn't known, or when the name gives its quality only by its
// extension (or not at all), though the grab held the release to one: an
// episode shown at 400 MB that is 21.4 GB downloaded in full. For a runtime
// known and not, and a quality the name states, gives by its extension only
// or doesn't give, every real size the engine refuses as too large, the
// size check refuses too.
func TestTheSizeCheckHoldsADownloadToTheEnginesSizeLimit(t *testing.T) {
	film := decision.Item{Kind: "film", Title: "Northlight", Year: 2024, OriginalLanguage: "english"}
	episode := decision.Item{Kind: "episode", Title: "Undertow", Year: 2025, Season: 1, Episodes: []int{1}, EpisodeIDs: []int64{701},
		OriginalLanguage: "english"}
	for _, c := range []struct {
		what    string
		item    decision.Item
		runtime int
		defs    []decision.QualityDefinition
		names   []string
	}{
		{"a film", film, 112, decision.DefaultDefinitions(), []string{"Northlight.2024.1080p.BluRay.x264-GRP", "Northlight.2024.mkv", "Northlight.2024-GRP"}},
		{"an episode", episode, 52, decision.DefaultTVDefinitions(), []string{"Undertow.S01E01.1080p.BluRay.x264-GRP", "Undertow.S01E01.mkv", "Undertow.S01E01-GRP"}},
	} {
		for _, runtime := range []int{c.runtime, 0} {
			for _, name := range c.names {
				t.Run(fmt.Sprintf("%s, runtime %d, %s", c.what, runtime, name), func(t *testing.T) {
					ctx := sizeCtx(t, decision.ProfileAny, c.defs)
					for i := range ctx.Profile.Items {
						if ctx.Profile.Items[i].QualityID == quality.Unknown.ID {
							ctx.Profile.Items[i].Allowed = true // a profile that takes a name giving no quality
						}
					}
					item := c.item
					item.RuntimeMin = runtime
					grabbed, ok := takenAtAPlausibleSize(ctx, item, name)
					if !ok {
						t.Fatalf("the engine takes %s (%s) at no plausible size: %v", name, grabbed.Quality.Name, grabbed.Rejections)
					}
					refused := 0
					for _, real := range []int64{grabbed.Candidate.Size * 3, 60 << 30, 400 << 30} {
						at := grabbed.Candidate
						at.Size = real
						engine := decision.Score(ctx, item, at)
						misfits, _, _ := judge(ctx, item, grabbed, real)
						t.Logf("%s at %s: engine %v; size check %v", engine.Quality.Name, decision.ShownBytes(real), engine.Rejections, misfits)
						if !engine.Has(decision.CodeSizeTooLarge) {
							continue
						}
						refused++
						if !codesOf(misfits)[decision.CodeSizeTooLarge] {
							t.Errorf("at %s the engine refuses it as too large, and the size check finds %v: it downloads in full", decision.ShownBytes(real), misfits)
						}
					}
					if refused == 0 {
						t.Errorf("the engine refuses %s (%s) at no size: nothing was compared", name, grabbed.Quality.Name)
					}
				})
			}
		}
	}
}

// takenAtAPlausibleSize is the engine's grab of name at the first size it
// takes it at: the release as the download keeps it.
func takenAtAPlausibleSize(ctx *decision.Context, item decision.Item, name string) (decision.Decision, bool) {
	var d decision.Decision
	for _, size := range []int64{400 << 20, 1 << 30, 2 << 30, 4 << 30, 8 << 30} {
		d = decision.Score(ctx, item, decision.Candidate{Title: name, Size: size})
		if d.Accepted() {
			d.Languages = []string{"english"}
			return d, true
		}
	}
	return d, false
}
