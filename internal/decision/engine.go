package decision

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// ParseFor parses a candidate title the way the engine does for item.
func ParseFor(item Item, title string) parser.Release {
	switch item.Kind {
	case "episode":
		return parser.ParseEpisode(title)
	case "album":
		return parser.ParseMusic(title)
	}
	return parser.ParseFilm(title)
}

// Evaluate runs every spec on every candidate and returns them ranked:
// accepted first (best first), then temporarily rejected, then permanently
// rejected. The best accepted one is marked Recommended; with an automatic
// search a delay profile may hold it back (PendingUntil, delay_pending).
func Evaluate(ctx *Context, item Item, cands []Candidate) []Decision {
	if dp := DelayProfileFor(ctx.DelayProfiles, item.Tags); dp != nil {
		ctx.preferred = dp.PreferredProtocol
	}
	out := make([]Decision, 0, len(cands))
	for _, c := range cands {
		out = append(out, evaluateOne(ctx, item, c))
	}
	Rank(ctx, out)
	applyDelay(ctx, item, out)
	return out
}

// Score computes quality, languages and custom-format matches for a
// title, exactly as Evaluate does. The Profiles preview uses it.
func Score(ctx *Context, item Item, c Candidate) Decision {
	return evaluateOne(ctx, item, c)
}

// ResolveLanguages is what a release's languages mean to custom formats,
// as in Radarr, for a title whose original language is original ("" when
// unknown): a release that names no language is taken to be in the
// original one, and "original" (a German DL release, say) is the original
// language itself. Formats, the importer's re-scoring and the library's
// rescore use it. The profile's language rule doesn't: it judges what a
// release names, and a guess as a guess (item 174, language_rule.go).
func ResolveLanguages(langs []string, original string) []string {
	if len(langs) == 1 && langs[0] == parser.LangUnknown && original != "" {
		return []string{original}
	}
	if i := slices.Index(langs, parser.LangOriginal); i >= 0 {
		langs = slices.Delete(slices.Clone(langs), i, i+1)
		if original != "" && !slices.Contains(langs, original) {
			langs = append(langs, original)
		}
		if len(langs) == 0 {
			langs = []string{parser.LangUnknown}
		}
	}
	return langs
}

func evaluateOne(ctx *Context, item Item, c Candidate) Decision {
	if !item.IsAlbum() && c.Size > 0 && c.Size < MinVideoSize {
		// A misread size, from any path (RSS matches a film by its title,
		// whatever the release's categories): unknown, not a few bytes.
		c.Size = 0
	}
	p := ParseFor(item, c.Title)
	langs := p.Languages
	if len(c.Languages) > 0 {
		langs = mergeLanguages(langs, c.Languages)
	}
	named := langs
	langs = ResolveLanguages(langs, item.OriginalLanguage)
	s := &evalState{ctx: ctx, item: item, cand: c, parsed: p, q: p.Quality.Quality, rev: p.Quality.Revision, langs: langs, named: named}
	s.rank, s.allowed = ctx.Profile.rank(s.q.ID)
	s.replace = replacing(ctx, item)
	fallback, byFallback := ctx.fallbackFor(item), false
	if !s.allowed && fallback && s.rank >= 0 && ctx.Profile.Fallback.Allows(s.q.ID) {
		s.allowed, byFallback = true, true
	}
	s.formats, s.score = ScoreFormats(ctx.Formats, ctx.Profile, FormatInput{
		Title: c.Title, Parsed: p, Quality: s.q, Languages: langs, OriginalLanguage: item.OriginalLanguage, Size: c.Size, IndexerFlags: c.IndexerFlags,
	})
	d := Decision{
		Candidate: c, Parsed: p, Quality: s.q, Revision: s.rev, Languages: langs,
		Formats: s.formats, Score: s.score, QualityRank: s.rank, Rejections: []Rejection{},
	}
	if d.Formats == nil {
		d.Formats = []FormatMatch{}
	}
	if c.Protocol == Torrent {
		var seeds bool
		s.minSeeders, s.seedersFrom, seeds = ctx.seedersFor(c, fallback)
		d.MinSeeders, byFallback = s.minSeeders, byFallback || seeds
	}
	d.Fallback, d.Replace = byFallback, s.replace
	for _, sp := range specs {
		if msg := sp.check(s); msg != "" {
			d.Rejections = append(d.Rejections, Rejection{Code: sp.code, Message: msg, Permanent: sp.permanent})
		}
	}
	return d
}

func mergeLanguages(a, b []string) []string {
	set := map[string]bool{}
	for _, l := range a {
		if l != parser.LangUnknown {
			set[l] = true
		}
	}
	for _, l := range b {
		set[l] = true
	}
	if len(set) == 0 {
		return []string{parser.LangUnknown}
	}
	out := make([]string, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// Rank sorts decisions in place (DECISION-ENGINE §6) and marks the best
// accepted one as recommended.
func Rank(ctx *Context, ds []Decision) {
	sort.SliceStable(ds, func(i, j int) bool { return better(ctx, ds[i], ds[j]) })
	for i := range ds {
		ds[i].Recommended = false
	}
	for i := range ds {
		if ds[i].Accepted() {
			ds[i].Recommended = true
			break
		}
	}
}

func bucket(d Decision) int {
	switch {
	case d.Accepted():
		return 0
	case d.TemporarilyRejected():
		return 1
	}
	return 2
}

// better reports whether a should be listed before b.
func better(ctx *Context, a, b Decision) bool {
	if ba, bb := bucket(a), bucket(b); ba != bb {
		return ba < bb
	}
	// A release that passes on its own goes before one only the profile's
	// fallback lets in (F16): the fallback lowers the bar only when nothing
	// clears it.
	if a.Fallback != b.Fallback && a.Accepted() {
		return !a.Fallback
	}
	// A 2160p that names no source ranks just below a named Bluray-1080p
	// (rankAt); every other quality where the ladder puts it.
	if ra, rb := ctx.Profile.decisionAt(a), ctx.Profile.decisionAt(b); ra != rb {
		return ra > rb
	}
	// While the disk fills up, a much smaller release of the same quality
	// goes first, ahead of the score (F18).
	if ctx.Disk.PreferSmaller {
		if sa, sb := sizeBucket(a), sizeBucket(b); sa != sb {
			return sa < sb
		}
	}
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	if ctx.Settings.PropersAndRepacks != PropersDoNotPrefer {
		if c := a.Revision.Compare(b.Revision); c != 0 {
			return c > 0
		}
	}
	if pref := preferredProtocol(ctx); pref != "" && a.Candidate.Protocol != b.Candidate.Protocol {
		return a.Candidate.Protocol == pref
	}
	// Series: more episodes per release first (a season pack over the same
	// episodes one by one), as Sonarr does.
	if ea, eb := episodeCount(a), episodeCount(b); ea != eb {
		return ea > eb
	}
	if a.Candidate.IndexerPriority != b.Candidate.IndexerPriority {
		return a.Candidate.IndexerPriority < b.Candidate.IndexerPriority
	}
	if a.Candidate.Protocol == Torrent && b.Candidate.Protocol == Torrent {
		la, lb := seedBucket(a.Candidate.Seeders), seedBucket(b.Candidate.Seeders)
		if la != lb {
			return la > lb
		}
	}
	if a.Candidate.Protocol == Usenet && b.Candidate.Protocol == Usenet {
		// Newer first, in whole hours so tiny differences don't dominate.
		ha := a.Candidate.Age(ctx.Now) / time.Hour
		hb := b.Candidate.Age(ctx.Now) / time.Hour
		if ha != hb {
			return ha < hb
		}
	}
	if da, db := sizeDistance(ctx, a), sizeDistance(ctx, b); da != db {
		return da < db
	}
	return a.Candidate.PublishDate.After(b.Candidate.PublishDate)
}

// seedBucket compares seeders on a log scale: 50 and 60 seeders tie.
func seedBucket(n int) int {
	if n <= 0 {
		return 0
	}
	return int(math.Round(math.Log10(float64(n)) * 10))
}

// sizeBucket compares sizes on a log scale, each bucket half again the one
// below it: 28 and 30 GB tie, 28 and 60 GB don't. A pack is compared by its
// size per episode. An unknown size ranks last, not as the smallest: while
// the disk fills up, a release nobody can measure isn't preferred.
func sizeBucket(d Decision) int {
	n := d.Candidate.Size / int64(max(episodeCount(d), 1))
	if n <= 0 {
		return math.MaxInt
	}
	return int(math.Round(math.Log(float64(n)) / math.Log(1.5)))
}

// sizeDistance is how far a release is from the preferred size (bytes), or
// 0 when there's no preferred size to compare with.
func sizeDistance(ctx *Context, d Decision) int64 {
	def, ok := ctx.Definitions[d.Quality.ID]
	if !ok || def.PreferredSize <= 0 || d.Candidate.Size <= 0 {
		return 0
	}
	// Runtime isn't known here; compare MB per minute on a 100-minute basis.
	pref := int64(def.PreferredSize * 100 * (1 << 20))
	diff := d.Candidate.Size - pref
	if diff < 0 {
		diff = -diff
	}
	return diff / (256 << 20) // 256 MB buckets
}

func preferredProtocol(ctx *Context) Protocol {
	if ctx.preferred != "" {
		return ctx.preferred
	}
	if len(ctx.DelayProfiles) == 0 {
		return ""
	}
	return ctx.DelayProfiles[len(ctx.DelayProfiles)-1].PreferredProtocol
}

// DelayProfileFor picks the delay profile for an item's tags: the
// lowest-ordered tagged profile sharing a tag, else the untagged default.
func DelayProfileFor(profiles []DelayProfile, tags []int) *DelayProfile {
	sorted := append([]DelayProfile(nil), profiles...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Order < sorted[j].Order })
	var def *DelayProfile
	for i := range sorted {
		p := &sorted[i]
		if len(p.Tags) == 0 {
			if def == nil {
				def = p
			}
			continue
		}
		for _, t := range p.Tags {
			for _, it := range tags {
				if t == it {
					return p
				}
			}
		}
	}
	return def
}

func applyDelay(ctx *Context, item Item, ds []Decision) {
	if ctx.Search == "manual" || ctx.Replace != nil || len(ds) == 0 || !ds[0].Recommended {
		return
	}
	if until, pending := PendingUntil(ctx, item, ds[0]); pending {
		holdUntil(&ds[0], until)
	}
}

// holdUntil marks a decision held by the delay profile until a time.
func holdUntil(d *Decision, until time.Time) {
	d.PendingUntil = until
	d.Rejections = append(d.Rejections, Rejection{
		Code: CodeDelayPending, Permanent: false,
		Message: "Waiting for the delay profile until " + until.Format("15:04 Mon 2 Jan") + " in case a better release turns up",
	})
}

// PendingUntil reports whether the delay profile holds d back, and until when.
func PendingUntil(ctx *Context, item Item, d Decision) (time.Time, bool) {
	dp := DelayProfileFor(ctx.DelayProfiles, item.Tags)
	if dp == nil {
		return time.Time{}, false
	}
	delay := dp.TorrentDelay
	if d.Candidate.Protocol == Usenet {
		delay = dp.UsenetDelay
	}
	if delay <= 0 || d.Candidate.PublishDate.IsZero() {
		return time.Time{}, false
	}
	if dp.BypassIfHighestQuality && d.QualityRank >= ctx.Profile.HighestAllowedRank() {
		return time.Time{}, false
	}
	if dp.BypassIfScoreAbove > 0 && d.Score >= dp.BypassIfScoreAbove {
		return time.Time{}, false
	}
	until := d.Candidate.PublishDate.Add(delay)
	if !ctx.Now.Before(until) {
		return time.Time{}, false
	}
	return until, true
}

// Best returns the decision to grab now, if any.
func Best(ds []Decision) (Decision, bool) {
	for _, d := range ds {
		if d.Recommended && d.Accepted() {
			return d, true
		}
	}
	return Decision{}, false
}

// QualityFor is a helper: the parsed quality of a file or release name.
func QualityFor(name string) quality.Quality { return parser.QualityOf(name) }

// SearchNote says in a few words why an automatic search grabbed nothing,
// for Discover and the library ("needs 20+ seeders · the best had 3").
// It is "" when something was accepted or nothing was found.
func SearchNote(ds []Decision) string {
	if len(ds) == 0 {
		return ""
	}
	need, best, seedOnly := 0, -1, false
	for _, d := range ds {
		if d.Accepted() {
			return ""
		}
		if len(d.Rejections) == 1 && d.Rejections[0].Code == CodeMinSeeders {
			if !seedOnly || d.MinSeeders < need {
				need = d.MinSeeders
			}
			seedOnly = true
			best = max(best, d.Candidate.Seeders)
		}
	}
	if seedOnly {
		return fmt.Sprintf("needs %d+ seeders · the best had %d", need, best)
	}
	// The closest candidate's reason, not another title's (item 117).
	if cs := closest(ds); len(cs[0].Rejections) > 0 {
		return cs[0].Rejections[0].Message
	}
	return ""
}
