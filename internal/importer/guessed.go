package importer

import (
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// sourceNamed reports whether any of a download's names (its file's, its
// release's, the grabbed release's) says where it came from. If none
// does, its quality is a guess, and the import's upgrade check ranks a
// 2160p one as the engine did (decision.IsUpgradeOf, v0.4.5).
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
