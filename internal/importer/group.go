package importer

import (
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// releaseGroup is the group whose release an import places, for the
// upgrade check: the grabbed release's, as the grab judged it, else the
// file's name's (a download with no grab record). A repack replaces only
// its own group's release, and a file renamed without its group mustn't
// turn down at the import what the grab took.
func releaseGroup(grabbed decision.Decision, p parser.Release) string {
	if g := grabbed.Parsed.ReleaseGroup; g != "" {
		return g
	}
	return p.ReleaseGroup
}
