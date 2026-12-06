package importer

import (
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// upgradeOver judges a finished download (of quality q, scoring score) over
// the file in place as the engine judged the grab (v0.4.5): a 2160p whose
// names all give no source ranks just below a named Bluray-1080p, and
// doesn't replace a file whose source is known. names are the download's
// file name, its release title and the grabbed release's title.
func upgradeOver(dctx *decision.Context, e *decision.ExistingFile, q parser.QualityResult, score int, episode bool, names ...string) bool {
	return decision.IsUpgradeOf(dctx.Profile, e, q.Quality.ID, !sourceNamed(episode, names...), score, q.Revision, dctx.Settings.PropersAndRepacks)
}

// sourceNamed reports whether any of names says where the release came
// from; if none does, its quality is a guess.
func sourceNamed(episode bool, names ...string) bool {
	for _, n := range names {
		if strings.TrimSpace(n) == "" {
			continue
		}
		q := parser.ParseQuality(n)
		if episode {
			q = parser.ParseEpisodeQuality(n)
		}
		if q.Named() {
			return true
		}
	}
	return false
}
