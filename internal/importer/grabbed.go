package importer

import (
	"fmt"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// releaseGroup is the group whose release an import places, for the
// upgrade check and the file's record: the grabbed release's, as the grab
// judged it, else the file's name's (a download with no grab record), as
// Radarr takes the download's title first. A repack replaces only its own
// group's release, and a video named without its group mustn't turn down
// at the import what the grab took, or be recorded with no group.
func releaseGroup(grabbed decision.Decision, p parser.Release) string {
	if g := grabbed.Parsed.ReleaseGroup; g != "" {
		return g
	}
	return p.ReleaseGroup
}

// notUpgradeDetail says why an import is no longer an upgrade: what the
// library has and what this is, and why a proper or repack didn't count
// ("It is a repack by OTHER, not by GRP, whose release you have.").
func notUpgradeDetail(have string, e *decision.ExistingFile, q parser.QualityResult, score int, group, propers string) string {
	s := fmt.Sprintf("You now have %s (score %d); this is %s (score %d).", have, e.CFScore, q.Quality.Name, score)
	if why := decision.RevisionWhyNot(e, q.Revision, score, group, false, propers); why != "" {
		s += " It is " + why + "."
	}
	return s
}

// fileQuality is the quality an import records for a file: the file name's
// when it names one, else the grabbed release's (parser.FileQuality); and
// the grabbed release's revision when that is newer. A repack's video is
// often named as the first release was, without REPACK: read off the name
// it was version 1, so the import turned down the repack the grab took as
// "not an upgrade any more".
func fileQuality(own parser.QualityResult, grabbed decision.Decision) parser.QualityResult {
	q := parser.FileQuality(own, grabbedQuality(grabbed))
	if grabbed.Candidate.Title != "" && grabbed.Revision.Compare(q.Revision) > 0 {
		q.Revision = grabbed.Revision
	}
	return q
}
