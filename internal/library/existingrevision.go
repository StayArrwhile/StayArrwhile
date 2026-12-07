package library

import (
	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// titleWordRevision is a library file's revision as the engine reads the
// release it came from. Files recorded before v0.4.5 (and by Found on disk)
// read their names whole, so a word of a title made one a proper ("The
// Proper Film", an episode called "A Proper Send Off"); the engine reads
// such a release as version 1 now, and an older revision never replaces a
// proper, so no copy of the file's quality could replace it. When the
// recorded revision is what the release name read whole gives, it is read
// again as the engine reads that name (parser.ParseRevision). A revision
// recorded from elsewhere (raised by the grab, Radarr's or Sonarr's, a file
// name that said more than its season pack's name) is kept.
func titleWordRevision(mf dbgen.MediaFile, rev quality.Revision) quality.Revision {
	if mf.SceneName == "" || (rev.Version < 2 && !rev.IsRepack && rev.Real == 0) {
		return rev
	}
	episode := mf.Kind == "episode"
	whole := parser.ParseQuality(mf.SceneName).Revision
	if episode {
		whole = parser.ParseEpisodeQuality(mf.SceneName).Revision
	}
	if whole != rev {
		return rev
	}
	return parser.ParseRevision(mf.SceneName, episode)
}
