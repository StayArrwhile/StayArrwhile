package parser

import (
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// A word of a title isn't a revision (StayArrwhile's own): "The Proper
// Film", a series called "Proper Manors" or an episode called "A Proper
// Send Off" is no proper, and "REAL STEEL" no REAL. parse reads the
// revision with the titles masked, and every place that records a file's
// revision reads it the same way (ParseFileQuality), so a file and the
// releases it is compared with agree.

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

// titleCaseTags are tags a name may write in Title Case, as words of an
// episode's title are: sources, codecs, editions and flags.
var titleCaseTags = map[string]bool{
	"proper": true, "repack": true, "rerip": true, "real": true, "internal": true, "uncensored": true, "uncut": true,
	"unrated": true, "extended": true, "remastered": true, "restored": true, "limited": true, "complete": true,
	"theatrical": true, "imax": true, "hybrid": true, "remux": true, "web": true, "webdl": true, "webrip": true,
	"hdrip": true, "dvdrip": true, "bdrip": true, "brrip": true, "bluray": true, "hdtv": true, "xvid": true, "divx": true,
	"hevc": true, "avc": true, "hdr": true, "sdr": true, "atmos": true, "multi": true, "dual": true, "dubbed": true,
	"subbed": true, "retail": true, "festival": true, "readnfo": true, "dirfix": true, "nfofix": true,
}

// revisionTagAt reports whether the word at j of an episode name's tokens
// is a tag rather than a word of a title, so that a revision word before
// it is a tag too: a source, codec, edition or flag ("Proper.Bluray",
// "Repack.Uncensored", "Proper.Internal"), a language ("Repack.German") or
// the release group ("Repack-Ntb").
func revisionTagAt(tokens string, locs [][]int, j int) bool {
	if j >= len(locs) {
		return false
	}
	w := tokens[locs[j][0]:locs[j][1]]
	if titleCaseTags[strings.ToLower(w)] || episodeQuality.source.is(" "+w+" ") || namesLanguage(w) {
		return true
	}
	return j == len(locs)-1 && locs[j][0] > 0 && tokens[locs[j][0]-1] == '-'
}

// episodeRevision is an episode's revision with its titles masked: the
// series' title, when a word other than its last is a revision word, and
// the episode's title after the numbering, all but a revision word where a
// tag goes (maskEpisodeRevisionTitle). Masking only takes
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

// ParseRevision is a release or file name's revision as the engine reads
// it (parse, as ParseFilm or ParseEpisode would): a word of its title
// isn't a proper, a repack or REAL. Only a name that holds a revision word
// is parsed whole for it.
func ParseRevision(name string, episode bool) quality.Revision {
	rules, parseAs := filmQuality, ParseFilm
	if episode {
		rules, parseAs = episodeQuality, ParseEpisode
	}
	rev := quality.Revision{Version: 1}
	if n := strings.TrimSpace(name); n != "" {
		rev = parseRevision(n, strings.TrimSpace(strings.ReplaceAll(n, "_", " ")), rules)
	}
	if rev.Version < 2 && !rev.IsRepack && rev.Real == 0 {
		return rev // masking a title only takes words away
	}
	if r := parseAs(name); r.Quality.Revision.Version >= 1 {
		return r.Quality.Revision
	}
	return rev
}

// ParseFileQuality is a file's quality as it is recorded: its name's
// (ParseQuality, or ParseEpisodeQuality for an episode) with the revision
// the engine reads (ParseRevision). Read whole, the file of a film called
// "The Proper Film" was recorded as a proper while its release had been
// grabbed as version 1, and no copy of its quality could replace it after:
// each read version 1, and an older revision never replaces a proper. The
// import and Found on disk read a file's quality here.
func ParseFileQuality(name string, episode bool) QualityResult {
	q := ParseQuality(name)
	if episode {
		q = ParseEpisodeQuality(name)
	}
	q.Revision = ParseRevision(name, episode)
	return q
}
