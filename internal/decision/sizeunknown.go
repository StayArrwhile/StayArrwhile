package decision

import (
	"fmt"
	"strings"
)

// CodeSizeUnknown: a film or episode release whose size isn't known (the
// indexer gave none, or one that couldn't be read), under a profile that
// limits size. It can't be checked, so it isn't taken by itself; a person
// may still grab it.
const CodeSizeUnknown = "size_unknown"

// MinVideoSize is a size no film or episode release can be under: 1 MB. A
// smaller one was misread (a site's cell that ran on past the unit, as
// 1337x's "21.4 GB29" read as 21 bytes did), so it is unknown. Every
// misreading seen was tens of bytes; a real 7-minute cartoon episode is 60
// MB, a 2-minute short a few MB.
const MinVideoSize = 1 << 20

// checkSizeKnown refuses a release of unknown size when the profile limits
// size: a size format it scores (the default "Size: over 10 GB" at -10000;
// a negated one, "not over 10 GB" at +100, would otherwise reward a size
// nobody knows), or a minimum or maximum for the release's quality. An
// unknown size matches no size condition and the quality's limits and the
// free-space floor skipped it, so it once passed every size rule: a release
// refused at 200 GB was taken at "0" over a good file. With no size rule it
// passes, as in Radarr. Music isn't judged here: an album's size says less.
func checkSizeKnown(s *evalState) string {
	if s.cand.Size > 0 || s.item.IsAlbum() {
		return ""
	}
	var against []string
	if minB, maxB, _, _, ok := sizeLimits(s); ok && (minB > 0 || maxB > 0) {
		against = append(against, "the size limits for "+s.q.Name)
	}
	for i := range s.ctx.Formats {
		f := &s.ctx.Formats[i]
		if s.ctx.Profile.FormatScores[f.ID] != 0 && f.judgesSize() {
			against = append(against, f.Name)
		}
	}
	if len(against) == 0 {
		return ""
	}
	who := s.cand.Indexer
	if who == "" {
		who = "the indexer"
	}
	return fmt.Sprintf("Size unknown: %s gave no size that could be read, so it can't be checked against %s; you can still grab it by hand from the release list",
		who, andList(against))
}

// judgesSize reports whether a format has a size condition.
func (cf *CustomFormat) judgesSize() bool {
	for _, s := range cf.Specs {
		if s.Implementation == SpecSize {
			return true
		}
	}
	return false
}

// andList is "A", "A and B", "A, B and C".
func andList(xs []string) string {
	if len(xs) <= 1 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}
