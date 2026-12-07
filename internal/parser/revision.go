package parser

import (
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// A word of a title isn't a revision (StayArrwhile's own): "The Proper
// Film", a series called "Proper Manors" or an episode called "A Proper
// Send Off" is no proper, and "REAL STEEL" no REAL. parse reads the
// revision with the titles masked.

// revisionWord reports whether a title's words hold a revision tag:
// PROPER, REPACK, RERIP or REAL in capitals.
func revisionWord(words string) bool {
	return properRe.is(words) || repackRe.is(words) || realRe.is(words)
}

// titleHead is a title without its last word, which is trusted as a title
// word only when another follows it: a tag the year or the numbering
// follows ("Film.PROPER.2024") is read as the title's last word.
func titleHead(title string) string {
	if i := strings.LastIndex(title, " "); i > 0 {
		return title[:i]
	}
	return ""
}

// episodeRevision is an episode's revision with its titles masked: the
// series' title, when a word other than its last is a revision word, and
// the episode's title after the numbering, all but a revision word that
// ends it, where a tag goes (maskEpisodeRevisionTitle). Masking only takes
// words away, so a name that reads as no revision is left as it is.
func episodeRevision(title string, r Release) quality.Revision {
	rev := r.Quality.Revision
	if rev.Version < 2 && !rev.IsRepack && rev.Real == 0 {
		return rev
	}
	masked := title
	if t := maskEpisodeRevisionTitle(r.releaseTokens); t != r.releaseTokens {
		masked = strings.Replace(masked, r.releaseTokens, t, 1)
	}
	if revisionWord(titleHead(r.Title)) {
		masked = maskTitle(masked, r.Title)
	}
	if masked == title {
		return rev
	}
	return parseRevision(masked, strings.TrimSpace(strings.ReplaceAll(masked, "_", " ")), episodeQuality)
}
