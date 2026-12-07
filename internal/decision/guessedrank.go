package decision

import "github.com/stayarrwhile/stayarrwhile/internal/quality"

// A 2160p release or file whose name gives no source has a quality guessed
// from the resolution alone: "Film.2024.2160p.x265" reads as HDTV-2160p,
// which ranks above Remux-1080p, and a fake 4K hides behind such a name
// (v0.4.5). So when releases are ranked against each other, and when an
// upgrade or the cutoff is judged, such a 2160p counts just below a
// Bluray-1080p that names its source: a true Bluray-1080p or Remux-1080p
// wins over it, and replaces it once it is the file. Its stored quality
// doesn't change, and every other quality ranks where its ladder puts it.

// rankAt is a quality's place on the profile's ladder on a doubled scale,
// which leaves a place just below each rung: guessed (a 2160p whose source
// is a guess) sits one below Bluray-1080p's place. Unknown qualities are
// -2.
func (p Profile) rankAt(qualityID int, guessed bool) int {
	r, _ := p.rank(qualityID)
	if guessed {
		if q, ok := quality.ByID(qualityID); ok && q.Resolution >= 2160 {
			if b, _ := p.rank(quality.Bluray1080p.ID); b >= 0 && b < r {
				return 2*b - 1
			}
		}
	}
	return 2 * r
}

// existingAt is where an existing file ranks (rankAt).
func (p Profile) existingAt(e *ExistingFile) int { return p.rankAt(e.QualityID, e.SourceGuessed) }

// decisionAt is where a decided release ranks (rankAt).
func (p Profile) decisionAt(d Decision) int {
	return p.rankAt(d.Quality.ID, d.Parsed.Quality.SourceGuessed)
}

// candidateAt is where the release being judged ranks (rankAt).
func candidateAt(s *evalState) int {
	return s.ctx.Profile.rankAt(s.q.ID, s.parsed.Quality.SourceGuessed)
}

// IsUpgradeOf is the engine's upgrade rule for a release known by its
// quality and whether its source is only a guess: a guessed 2160p counts
// just below Bluray-1080p (rankAt), and doesn't replace a file whose source
// is known (guessedOverKnown). The importer checks a finished download with
// it, and the engine judges a release over a file, or beside a queued
// release, with it (upgradeOver), so the two never disagree. candGroup and
// anime are as for IsUpgrade.
func IsUpgradeOf(p Profile, e *ExistingFile, qualityID int, guessed bool, candScore int, candRev quality.Revision, candGroup string, anime bool,
	propers string) bool {
	if q, ok := quality.ByID(qualityID); ok && guessed && q.Resolution >= 2160 && e != nil && !e.SourceGuessed {
		return false
	}
	return isUpgradeAt(p, e, p.rankAt(qualityID, guessed), candScore, candRev, candGroup, anime, propers)
}

// upgradeOver is IsUpgradeOf for the release being judged, over e: the
// title's file, or a release already downloading for it, judged as if it
// were the file (checkQueue).
func upgradeOver(s *evalState, e *ExistingFile) bool {
	return IsUpgradeOf(s.ctx.Profile, e, s.q.ID, s.parsed.Quality.SourceGuessed, s.score, s.rev, s.parsed.ReleaseGroup, s.item.IsAnime(),
		s.ctx.Settings.PropersAndRepacks)
}

// isUpgradeAt is IsUpgrade with the candidate's place on the doubled scale
// (rankAt). Nothing is an upgrade over a file a person keeps as it is
// (ExistingFile.Kept): only their Replace anyway takes a copy over it.
func isUpgradeAt(p Profile, e *ExistingFile, candAt, candScore int, candRev quality.Revision, candGroup string, anime bool, propers string) bool {
	if e == nil {
		return true
	}
	if e.Kept {
		return false
	}
	exAt := p.existingAt(e)
	switch {
	case candAt > exAt:
		return exAt < 2*p.cutoffRank()
	case candAt < exAt:
		return false
	}
	// Same quality: a proper or repack, or a better custom-format score.
	// "Treat like any release" (doNotPrefer) leaves the revision out
	// altogether, as in Radarr: a proper is no upgrade by being one, and an
	// older revision with a better score is.
	if propers != PropersDoNotPrefer {
		rev := candRev.Compare(e.Revision)
		if rev > 0 && propers != PropersDoNotUpgrade && revisionWhyNot(e, candRev, candScore, candGroup, anime) == "" {
			return true
		}
		if rev < 0 {
			return false
		}
	}
	return e.CFScore < p.CutoffFormatScore && candScore >= e.CFScore+max(p.MinUpgradeFormatScore, 1)
}
