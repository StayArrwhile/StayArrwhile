package decision

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Rejection codes. Permanent ones first (DECISION-ENGINE §5).
const (
	CodeUnknownItem = "unknown_item"
	// CodeAmbiguousItem: it may be this title, or another of the same name
	// (an album's year that fits two, item 158 Q-4; a film name with no
	// year); never taken by itself, but the owner may Override.
	CodeAmbiguousItem     = "ambiguous_item"
	CodeQualityNotAllowed = "quality_not_allowed"
	CodeNotUpgrade        = "not_upgrade"
	CodeCutoffMet         = "cutoff_met"
	CodeSizeTooSmall      = "size_too_small"
	CodeSizeTooLarge      = "size_too_large"
	CodeScoreBelowMin     = "cf_score_below_min"
	CodeRequiredFormat    = "required_format_missing"
	CodeWrongLanguage     = "wrong_language"
	CodeBlocklisted       = "blocklisted"
	CodeSample            = "sample"
	CodePassworded        = "passworded"
	CodeHardcodedSubs     = "hardcoded_subs"
	CodeSeasonPack        = "season_pack_not_wanted"
	CodeWrongEdition      = "wrong_edition"
	// CodeDiscography ("discography_pack") is in music.go.

	CodeInQueue            = "already_in_queue"
	CodeDelayPending       = "delay_pending"
	CodeIndexerUnavailable = "indexer_unavailable"
	CodeRetention          = "retention_exceeded"
	CodeMinSeeders         = "min_seeders"
	CodeNotAvailable       = "not_available_yet"
	CodeFreeSpace          = "free_space_below_floor"
	CodeUpgradesPaused     = "upgrades_paused"
)

// PropersAndRepacks controls whether propers count as upgrades.
const (
	PropersPreferAndUpgrade = "preferAndUpgrade"
	PropersDoNotUpgrade     = "doNotUpgrade"
	PropersDoNotPrefer      = "doNotPrefer"
)

// Settings are the engine's owner-editable knobs.
type Settings struct {
	MinSeeders        int    `json:"minSeeders"`
	RetentionDays     int    `json:"retentionDays"` // 0 = unlimited
	FreeSpaceFloor    int64  `json:"freeSpaceFloor"`
	BlockHardSubs     bool   `json:"blockHardSubs"`
	PropersAndRepacks string `json:"propersAndRepacks"`
}

// DefaultSettings follow Radarr's defaults and ARCHITECTURE §9.
func DefaultSettings() Settings {
	return Settings{MinSeeders: 1, FreeSpaceFloor: 100 << 30, BlockHardSubs: true, PropersAndRepacks: PropersPreferAndUpgrade}
}

// Queued is a release already in the download queue for the item.
type Queued struct {
	Title     string
	QualityID int
	Score     int
	Revision  quality.Revision
	// Group is its release group ("" unknown).
	Group    string
	Progress float64
}

// Blocked is a blocklist entry that matched.
type Blocked struct {
	At     time.Time
	Reason string
}

// Context is everything the engine needs besides the candidates.
type Context struct {
	Now           time.Time
	Profile       Profile
	Definitions   map[int]QualityDefinition
	Formats       []CustomFormat
	DelayProfiles []DelayProfile
	Settings      Settings
	// Search is "manual", "auto" or "rss". Delay profiles apply to the
	// automatic kinds only.
	Search string

	// Lookups; nil means "nothing to report".
	Blocklisted        func(c Candidate) *Blocked
	InQueue            func(item Item) *Queued
	IndexerUnavailable func(indexerID int) string
	// IndexerMinSeeders is the indexer's own minimum for torrents (0 = none).
	IndexerMinSeeders func(indexerID int) int
	// FreeSpace is free bytes at the item's root folder, or -1 if unknown.
	FreeSpace int64
	// Location names the free-space mount in messages.
	Location string
	// FallbackOn applies the profile's fallback (F16) to the title: it has
	// waited long enough for the profile's own qualities. It never applies
	// to releases over a title that has a file.
	FallbackOn bool
	// FallbackEpisodes, for a series, are the episodes (their rows' ids) the
	// fallback may take: each has waited the fallback's days itself, or was
	// already missing when the owner lowered the bar (item 157 D-7). A
	// release over any other episode gets none, so an episode that aired
	// today isn't taken at a fallback quality and replaced an hour later.
	// nil: no such limit (a film, an album).
	FallbackEpisodes map[int64]bool
	// Disk is the disk-aware stage at the title's root folder (F18).
	Disk DiskStage

	preferred Protocol
}

// DiskStage is what the library does while its disk fills up (F18), before
// the free-space floor stops every grab.
type DiskStage struct {
	// PreferSmaller ranks a much smaller release first among those of the
	// same quality, ahead of the custom-format score. Quality is never
	// traded for size.
	PreferSmaller bool `json:"preferSmaller"`
	// PauseUpgrades holds releases that would replace a file the title
	// already has. Titles with no file are still grabbed.
	PauseUpgrades bool `json:"pauseUpgrades"`
	// Why says it in plain words for the rejection: "180 GB free on /media,
	// under 200 GB".
	Why string `json:"why,omitempty"`
}

// fallbackFor reports whether the profile's fallback applies to item. It
// never does in a profile with upgrades off: the fallback's file would be
// kept for good, though the fallback promises to upgrade it (item 157 D-6).
// For a series, every episode the release covers must be one the fallback
// may take (FallbackEpisodes, D-7).
func (c *Context) fallbackFor(item Item) bool {
	if !c.FallbackOn || item.Existing != nil || !c.Profile.UpgradeAllowed {
		return false
	}
	if item.Kind == "episode" && c.FallbackEpisodes != nil {
		if len(item.EpisodeIDs) == 0 {
			return false
		}
		for _, id := range item.EpisodeIDs {
			if !c.FallbackEpisodes[id] {
				return false
			}
		}
	}
	return true
}

type evalState struct {
	ctx    *Context
	item   Item
	cand   Candidate
	parsed parser.Release
	q      quality.Quality
	rev    quality.Revision
	langs  []string
	// named are the languages the release itself names (the parser's and
	// the indexer's), before ResolveLanguages guesses for one that names
	// none: what the profile's language rule judges (item 174).
	named   []string
	formats []FormatMatch
	score   int
	rank    int
	allowed bool
	// minSeeders and seedersFrom: what a torrent needs, and who says so.
	minSeeders  int
	seedersFrom string
}

type spec struct {
	code      string
	permanent bool
	check     func(s *evalState) string // "" = accept, else the plain-English reason
}

// specs run in this order; every one runs.
var specs = []spec{
	{CodeUnknownItem, true, checkIdentity},
	{CodeAmbiguousItem, true, checkAmbiguity},
	{CodeQualityNotAllowed, true, checkQualityAllowed},
	{CodeCutoffMet, true, checkCutoff},
	{CodeNotUpgrade, true, checkUpgrade},
	{CodeSizeTooSmall, true, checkSizeMin},
	{CodeSizeTooLarge, true, checkSizeMax},
	{CodeSizeUnknown, true, checkSizeKnown},
	{CodeScoreBelowMin, true, checkMinScore},
	{CodeRequiredFormat, true, checkRequiredFormats},
	{CodeWrongLanguage, true, checkLanguage},
	{CodeBlocklisted, true, checkBlocklist},
	{CodeSample, true, checkSample},
	{CodePassworded, true, checkPassworded},
	{CodeHardcodedSubs, true, checkHardSubs},
	{CodeSeasonPack, true, checkSeasonPack},
	{CodeDiscography, true, checkDiscography},
	{CodeWrongEdition, true, checkEdition},

	{CodeInQueue, false, checkQueue},
	{CodeIndexerUnavailable, false, checkIndexer},
	{CodeRetention, false, checkRetention},
	{CodeMinSeeders, false, checkSeeders},
	{CodeNotAvailable, false, checkAvailability},
	{CodeFreeSpace, false, checkFreeSpace},
	{CodeUpgradesPaused, false, checkUpgradesPaused},
}

// SpecCodes lists every rejection code the engine can produce.
func SpecCodes() []string {
	out := make([]string, 0, len(specs)+1)
	for _, s := range specs {
		out = append(out, s.code)
	}
	return append(out, CodeDelayPending)
}

func describeTitle(p parser.Release) string {
	if p.Title == "" {
		return "this release"
	}
	if p.Year > 0 {
		return fmt.Sprintf("%q (%d)", p.Title, p.Year)
	}
	return fmt.Sprintf("%q", p.Title)
}

func checkIdentity(s *evalState) string {
	it := s.item
	if it.IsEpisode() {
		return checkEpisodeIdentity(s)
	}
	if it.IsAlbum() {
		return checkAlbumIdentity(s)
	}
	// An indexer that reports the film's id is trusted over the name.
	if s.cand.TMDbID != 0 && it.TMDbID != 0 {
		if s.cand.TMDbID == it.TMDbID {
			return ""
		}
		return fmt.Sprintf("The indexer says this is TMDB %d, not %s (TMDB %d)", s.cand.TMDbID, it.Title, it.TMDbID)
	}
	if s.cand.IMDbID != "" && it.IMDbID != "" {
		if strings.EqualFold(s.cand.IMDbID, it.IMDbID) {
			return ""
		}
		return fmt.Sprintf("The indexer says this is %s, not %s (%s)", s.cand.IMDbID, it.Title, it.IMDbID)
	}
	if s.parsed.Kind == "unknown" || s.parsed.Title == "" {
		return "Couldn't read a title from this release name"
	}
	want := parser.CleanTitle(it.Title)
	got := parser.CleanTitle(s.parsed.Title)
	ok := got == want
	for _, alt := range it.AltTitles {
		if got == parser.CleanTitle(alt) {
			ok = true
		}
	}
	name := fmt.Sprintf("%s (%d)", it.Title, it.Year)
	if !ok {
		return fmt.Sprintf("Couldn't match %s to %s", describeTitle(s.parsed), name)
	}
	if s.parsed.Year != 0 && it.Year != 0 && s.parsed.Year != it.Year {
		return fmt.Sprintf("Wrong year: %d, the film is %s", s.parsed.Year, name)
	}
	return ""
}

// checkAmbiguity refuses a release that may be this title or another of
// the same name: an album's year that fits two (checkAlbumAmbiguity), or a
// film name with no year when the library or TMDB knows another film of
// that title, or TMDB can't be asked. It's never taken by itself, but the
// owner knows which it is, so Override takes it, as for an album. (It was
// unknown_item, which nothing can override, even with TMDB down.)
func checkAmbiguity(s *evalState) string {
	if s.item.IsAlbum() {
		return checkAlbumAmbiguity(s)
	}
	return checkFilmAmbiguity(s)
}

// checkFilmAmbiguity: a film name with no year can't tell same-titled films
// apart. An indexer's TMDB or IMDb id settles it either way (checkIdentity),
// and a name that isn't this film's is unknown_item, not this.
func checkFilmAmbiguity(s *evalState) string {
	it := s.item
	if it.IsEpisode() || s.parsed.Year != 0 ||
		(s.cand.TMDbID != 0 && it.TMDbID != 0) || (s.cand.IMDbID != "" && it.IMDbID != "") || checkIdentity(s) != "" {
		return ""
	}
	if why := YearlessAmbiguity(it, s.parsed.Title); why != "" {
		return why + ". Override takes it for this one"
	}
	return ""
}

// YearlessAmbiguity is why a film name with no year can't be taken for a
// film, or "" when it can. The library mustn't hold another film of that
// title (a remake, audit R1-10), and TMDB mustn't know one either (item
// 149: Dune.2160p… was imported as Dune 1984, most likely being the 2021
// film). The importer asks the same question.
func YearlessAmbiguity(it Item, title string) string {
	if len(it.SameTitleYears) > 0 {
		return fmt.Sprintf("No year in the name, and the library has %d films called %s: can't tell which this is", len(it.SameTitleYears)+1, it.Title)
	}
	if it.OtherFilms == nil {
		return ""
	}
	years, err := it.OtherFilms(title)
	if err != nil {
		return fmt.Sprintf("No year in the name, and TMDB couldn't be asked whether another film is called %s: search again later", title)
	}
	if len(years) == 0 {
		return ""
	}
	known := make([]string, 0, len(years)+1)
	for _, y := range append([]int{it.Year}, years...) {
		if y > 0 {
			known = append(known, strconv.Itoa(y))
		}
	}
	slices.Sort(known)
	known = slices.Compact(known)
	return fmt.Sprintf("No year in the name, and there's more than one film called %s (%s): can't tell which this is", title, strings.Join(known, ", "))
}

func checkQualityAllowed(s *evalState) string {
	if s.allowed {
		return ""
	}
	if s.q.ID == quality.Unknown.ID {
		return fmt.Sprintf("Couldn't tell the quality, and profile %s doesn't allow Unknown", s.ctx.Profile.Name)
	}
	return fmt.Sprintf("%s isn't allowed in profile %s", s.q.Name, s.ctx.Profile.Name)
}

func existingName(e *ExistingFile) string {
	q, _ := quality.ByID(e.QualityID)
	return q.Name
}

// CutoffMet reports whether an existing file satisfies the profile. A 2160p
// file whose source is a guess counts just below Bluray-1080p (rankAt).
func CutoffMet(p Profile, e *ExistingFile) bool {
	if e == nil {
		return false
	}
	return p.existingAt(e) >= 2*p.cutoffRank() && e.CFScore >= p.CutoffFormatScore
}

func checkCutoff(s *evalState) string {
	e := s.item.Existing
	if e == nil || !CutoffMet(s.ctx.Profile, e) {
		return ""
	}
	if s.ctx.Profile.CutoffFormatScore > 0 {
		return fmt.Sprintf("Cutoff already met: you have %s scoring %d; the cutoff is %s at %d",
			existingName(e), e.CFScore, s.ctx.Profile.CutoffName(), s.ctx.Profile.CutoffFormatScore)
	}
	return fmt.Sprintf("Cutoff already met: you have %s; the cutoff is %s", existingName(e), s.ctx.Profile.CutoffName())
}

// IsUpgrade applies DECISION-ENGINE §3 to a candidate (at ladder position
// candRank, its source named) over an existing file; a 2160p file whose
// source is a guess counts just below Bluray-1080p (rankAt). candGroup is
// the candidate's release group ("" unknown); anime says the title is an
// anime series, where a new version (v2) is its own group's fix.
func IsUpgrade(p Profile, e *ExistingFile, candRank, candScore int, candRev quality.Revision, candGroup string, anime bool, propers string) bool {
	return isUpgradeAt(p, e, 2*candRank, candScore, candRev, candGroup, anime, propers)
}

// guessedOverKnown is a 2160p release that names no source over a file
// whose source is known. Its quality is a guess from the resolution alone
// ("2160p.x265" reads as HDTV-2160p, which ranks above a Remux-1080p), and
// a fake 4K hides behind such names, so it may fill a title with no file,
// or replace a file whose quality is a guess too, but it doesn't replace a
// known source. At 1080p and below a guess upgrades as before: fansub
// groups name no source, and their 1080p is worth taking over a 720p.
func guessedOverKnown(s *evalState, e *ExistingFile) bool {
	return s.parsed.Quality.SourceGuessed && s.q.Resolution >= 2160 && !e.SourceGuessed
}

// RevisionWhyNot says why a candidate's newer revision of the file's own
// quality (a proper, repack or v2) doesn't replace the file by being one,
// for the engine's and the import's "not an upgrade"; "" when it does, or
// when the candidate isn't a newer revision or the setting leaves
// revisions out.
func RevisionWhyNot(e *ExistingFile, rev quality.Revision, score int, group string, anime bool, propers string) string {
	if e == nil || propers == PropersDoNotUpgrade || propers == PropersDoNotPrefer || rev.Compare(e.Revision) <= 0 {
		return ""
	}
	return revisionWhyNot(e, rev, score, group, anime)
}

// revisionWhyNot says why a proper, repack or new version of the file's own
// quality doesn't replace the file by being one, or "" when it does. As in
// Radarr, a repack is a group's fix of its own release, so only one by the
// file's own group counts; a proper fixes another group's release, so any
// group's does. On an anime series a new version (v2) is a group's fix of
// its own release too, as in Sonarr: [Erai-raws]'s 19v2 isn't a fix of
// [SubsPlease]'s 19. And none counts with a lower custom-format score
// than the file's: a proper by a group the profile scores down replaced a
// file that scored far better. One that doesn't count may still be an
// upgrade on its score, as any release of the same quality is.
func revisionWhyNot(e *ExistingFile, rev quality.Revision, score int, group string, anime bool) string {
	what, own := "proper", rev.IsRepack
	switch {
	case rev.IsRepack:
		what = "repack"
	case anime && rev.Version > e.Revision.Version:
		what, own = fmt.Sprintf("v%d", rev.Version), true
	}
	switch {
	case score < e.CFScore:
		return fmt.Sprintf("a %s scoring %d, under your file's %d", what, score, e.CFScore)
	case !own:
		return ""
	case e.ReleaseGroup == "":
		return fmt.Sprintf("a %s, and your file's release group isn't known", what)
	case group == "":
		return fmt.Sprintf("a %s by a group that isn't named", what)
	case !strings.EqualFold(group, e.ReleaseGroup):
		return fmt.Sprintf("a %s by %s, not by %s, whose release you have", what, group, e.ReleaseGroup)
	}
	return ""
}

func checkUpgrade(s *evalState) string {
	e := s.item.Existing
	if e == nil || CutoffMet(s.ctx.Profile, e) {
		return "" // no file, or the cutoff rule already explained it
	}
	if !s.ctx.Profile.UpgradeAllowed {
		return fmt.Sprintf("You already have %s and upgrades are off in profile %s", existingName(e), s.ctx.Profile.Name)
	}
	candAt := candidateAt(s)
	if isUpgradeAt(s.ctx.Profile, e, candAt, s.score, s.rev, s.parsed.ReleaseGroup, s.item.IsAnime(), s.ctx.Settings.PropersAndRepacks) {
		if guessedOverKnown(s, e) {
			return fmt.Sprintf("Not an upgrade: the name doesn't say where it came from, so %s is only a guess from its resolution, and your %s's source is known",
				s.q.Name, existingName(e))
		}
		return ""
	}
	exAt := s.ctx.Profile.existingAt(e)
	switch {
	case candAt < exAt && s.parsed.Quality.SourceGuessed && s.q.Resolution >= 2160:
		return fmt.Sprintf("Not an upgrade: the name doesn't say where it came from, so %s is only a guess from its resolution and counts below your %s",
			s.q.Name, existingName(e))
	case candAt < exAt:
		return fmt.Sprintf("Not an upgrade: %s is lower than your %s", s.q.Name, existingName(e))
	case candAt > exAt:
		return fmt.Sprintf("Not an upgrade: your %s already meets the cutoff %s", existingName(e), s.ctx.Profile.CutoffName())
	}
	need := e.CFScore + max(s.ctx.Profile.MinUpgradeFormatScore, 1)
	if why := RevisionWhyNot(e, s.rev, s.score, s.parsed.ReleaseGroup, s.item.IsAnime(), s.ctx.Settings.PropersAndRepacks); why != "" {
		return fmt.Sprintf("Not an upgrade: %s, and as %s its score %d doesn't reach %d", why, s.q.Name, s.score, need)
	}
	return fmt.Sprintf("Not an upgrade: same quality (%s) and score %d doesn't reach %d", s.q.Name, s.score, need)
}

// sizeLimits are the quality's size limits for a release, in bytes, with
// the playing time each was judged on ("a 112-minute film"). With the
// runtime known they are SizeLimits'. A film or episode whose runtime
// isn't known yet is judged over the runtimes it likely has
// (runtimeRange): it once had no size limits at all.
func sizeLimits(s *evalState) (minB, maxB float64, minOn, maxOn string, ok bool) {
	if s.item.RuntimeMin > 0 {
		minB, maxB, ok = SizeLimits(s.ctx, s.item, s.q.ID)
		return minB, maxB, sizeSubject(s.item), sizeSubject(s.item), ok
	}
	def, found := s.ctx.Definitions[s.q.ID]
	if !found || s.item.IsAlbum() {
		return 0, 0, "", "", false
	}
	lo, hi, minOn, maxOn := runtimeRange(s.item)
	return def.MinSize * lo * (1 << 20), def.MaxSize * hi * (1 << 20), minOn, maxOn, true
}

// SizeLimits are a quality's size limits in bytes for an item's runtime (a
// limit of 0 is none); ok is false when there are none to judge by. A
// release and a file in place (the fit check) are held to the same ones
// while the runtime is known; with none, a release is judged over the
// runtimes it likely has (sizeLimits) and a file in place isn't judged.
func SizeLimits(ctx *Context, item Item, qualityID int) (minB, maxB float64, ok bool) {
	def, found := ctx.Definitions[qualityID]
	if !found || item.RuntimeMin <= 0 {
		return 0, 0, false
	}
	rt := float64(item.RuntimeMin)
	return def.MinSize * rt * (1 << 20), def.MaxSize * rt * (1 << 20), true
}

func checkSizeMin(s *evalState) string {
	minB, _, on, _, ok := sizeLimits(s)
	if !ok || s.cand.Size <= 0 || minB <= 0 || float64(s.cand.Size) >= minB {
		return ""
	}
	return fmt.Sprintf("Too small: %s is under the %s minimum for %s on %s",
		FormatBytes(s.cand.Size), FormatBytes(int64(minB)), s.q.Name, on)
}

func checkSizeMax(s *evalState) string {
	_, maxB, _, on, ok := sizeLimits(s)
	if !ok || s.cand.Size <= 0 || maxB <= 0 || float64(s.cand.Size) <= maxB {
		return ""
	}
	return fmt.Sprintf("Too large: %s is over the %s limit for %s on %s",
		FormatBytes(s.cand.Size), FormatBytes(int64(maxB)), s.q.Name, on)
}

// checkMinScore names the formats that pulled the score down, and the next
// step where a built-in one may have refused what the owner wants (a film
// shot at 60 fps whose name doesn't say HFR).
func checkMinScore(s *evalState) string {
	if s.score >= s.ctx.Profile.MinFormatScore {
		return ""
	}
	msg := fmt.Sprintf("Custom format score %d is below the profile minimum of %d", s.score, s.ctx.Profile.MinFormatScore)
	var by, hints []string
	for _, f := range s.formats {
		if f.Score < 0 {
			by = append(by, fmt.Sprintf("%s %d", f.Name, f.Score))
			if h, ok := formatHints[f.Name]; ok {
				hints = append(hints, h)
			}
		}
	}
	if len(by) > 0 {
		msg += " (" + strings.Join(by, ", ") + ")"
	}
	if len(hints) > 0 {
		msg += ". " + strings.Join(hints, ". ")
	}
	return msg
}

func checkRequiredFormats(s *evalState) string {
	var missing []string
	for _, id := range s.ctx.Profile.RequiredFormats {
		found := false
		for _, m := range s.formats {
			if m.ID == id {
				found = true
			}
		}
		if !found {
			name := fmt.Sprintf("#%d", id)
			for _, f := range s.ctx.Formats {
				if f.ID == id {
					name = f.Name
				}
			}
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("Missing required custom format: %s", strings.Join(missing, ", "))
}

// wantedLanguage resolves the profile language for an item.
func wantedLanguage(p Profile, it Item) string {
	switch l := strings.ToLower(p.Language); l {
	case "", "any":
		return ""
	case "original":
		return it.OriginalLanguage
	default:
		return l
	}
}

func checkBlocklist(s *evalState) string {
	if s.ctx.Blocklisted == nil {
		return ""
	}
	b := s.ctx.Blocklisted(s.cand)
	if b == nil {
		return ""
	}
	msg := "Blocklisted"
	if !b.At.IsZero() {
		msg += " on " + b.At.Format("2 Jan")
	}
	if b.Reason != "" {
		msg += ": " + b.Reason
	}
	return msg
}

func checkSample(s *evalState) string {
	if s.parsed.Flags.Sample {
		return "This is a sample, not the full release"
	}
	return ""
}

func checkPassworded(s *evalState) string {
	if s.parsed.Flags.Passworded {
		return "The release is password-protected"
	}
	return ""
}

func checkHardSubs(s *evalState) string {
	if s.ctx.Settings.BlockHardSubs && s.parsed.Flags.HardSubs {
		return "Has subtitles burned into the picture, which your settings block"
	}
	return ""
}

func checkSeasonPack(s *evalState) string {
	if s.item.IsEpisode() {
		return checkEpisodePack(s)
	}
	return ""
}

func checkEdition(s *evalState) string {
	want := s.item.WantedEdition
	if want == "" {
		return ""
	}
	got := s.parsed.Edition
	if got != "" && strings.Contains(parser.CleanTitle(got), parser.CleanTitle(want)) {
		return ""
	}
	if got == "" {
		got = "standard"
	}
	return fmt.Sprintf("Wrong edition: %s, wanted %s", got, want)
}

func checkQueue(s *evalState) string {
	if s.ctx.InQueue == nil {
		return ""
	}
	q := s.ctx.InQueue(s.item)
	if q == nil {
		return ""
	}
	// The queued release is judged as if it were the file (Radarr's and
	// Sonarr's queue rule): only a real upgrade over it, under the cutoff
	// and the minimum score step, is grabbed beside it. A merely higher rank
	// or score was let through before, and the importer then turned that
	// download down as "not an upgrade any more" (audit R1-2).
	queued := &ExistingFile{QualityID: q.QualityID, CFScore: q.Score, Revision: q.Revision, ReleaseGroup: q.Group,
		SourceGuessed: ParseFor(s.item, q.Title).Quality.SourceGuessed}
	if s.ctx.Profile.UpgradeAllowed && isUpgradeAt(s.ctx.Profile, queued, candidateAt(s), s.score, s.rev, s.parsed.ReleaseGroup, s.item.IsAnime(),
		s.ctx.Settings.PropersAndRepacks) {
		return ""
	}
	return fmt.Sprintf("Already downloading %s (%d%%)", q.Title, int(q.Progress*100))
}

func checkIndexer(s *evalState) string {
	if s.ctx.IndexerUnavailable == nil {
		return ""
	}
	return s.ctx.IndexerUnavailable(s.cand.IndexerID)
}

func checkRetention(s *evalState) string {
	days := s.ctx.Settings.RetentionDays
	if s.cand.Protocol != Usenet || days <= 0 || s.cand.PublishDate.IsZero() {
		return ""
	}
	age := s.cand.Age(s.ctx.Now)
	if age <= time.Duration(days)*24*time.Hour {
		return ""
	}
	return fmt.Sprintf("Posted %d days ago, past your %d-day Usenet retention", int(age.Hours()/24), days)
}

func checkSeeders(s *evalState) string {
	if s.cand.Protocol != Torrent {
		return ""
	}
	min, from := s.minSeeders, s.seedersFrom
	if min <= 0 || s.cand.Seeders >= min {
		return ""
	}
	switch from {
	case "profile":
		return fmt.Sprintf("Only %d seeders; profile %s needs at least %d", s.cand.Seeders, s.ctx.Profile.Name, min)
	case "fallback":
		return fmt.Sprintf("Only %d seeders; even profile %s's fallback needs at least %d", s.cand.Seeders, s.ctx.Profile.Name, min)
	case "indexer":
		name := s.cand.Indexer
		if name == "" {
			name = fmt.Sprintf("#%d", s.cand.IndexerID)
		}
		return fmt.Sprintf("Only %d seeders; indexer %s needs at least %d", s.cand.Seeders, name, min)
	}
	return fmt.Sprintf("Only %d seeders; needs at least %d", s.cand.Seeders, min)
}

// MinSeedersFor is the fewest seeders a torrent needs: the highest of the
// profile's, the indexer's and the Media management minimum. from names
// the one that set it ("profile", "indexer" or "settings"); on a tie the
// profile is named first, then the indexer. Usenet releases are exempt
// (the spec checks the protocol).
func (c *Context) MinSeedersFor(cand Candidate) (n int, from string) {
	return c.minSeeders(cand, c.Profile.MinSeeders, "profile")
}

func (c *Context) minSeeders(cand Candidate, profileMin int, profileFrom string) (n int, from string) {
	n, from = c.Settings.MinSeeders, "settings"
	if c.IndexerMinSeeders != nil {
		if ix := c.IndexerMinSeeders(cand.IndexerID); ix >= n && ix > 0 {
			n, from = ix, "indexer"
		}
	}
	if p := profileMin; p >= n && p > 0 {
		n, from = p, profileFrom
	}
	return n, from
}

// seedersFor is MinSeedersFor with the profile's fallback, when it applies
// to the title: its lower floor stands in for the profile's minimum.
// byFallback reports whether the floor is what lets this torrent in.
func (c *Context) seedersFor(cand Candidate, fallback bool) (n int, from string, byFallback bool) {
	n, from = c.MinSeedersFor(cand)
	if !fallback || c.Profile.fallbackMinSeeders() >= c.Profile.MinSeeders {
		return n, from, false
	}
	low, lowFrom := c.minSeeders(cand, c.Profile.fallbackMinSeeders(), "fallback")
	return low, lowFrom, cand.Seeders < n && cand.Seeders >= low
}

func checkAvailability(s *evalState) string {
	if s.item.AvailableFrom.IsZero() || !s.ctx.Now.Before(s.item.AvailableFrom) {
		return ""
	}
	return fmt.Sprintf("Not available yet: counts as released from %s", s.item.AvailableFrom.Format("Mon 2 Jan 2006"))
}

func checkFreeSpace(s *evalState) string {
	if s.ctx.FreeSpace < 0 || s.ctx.Settings.FreeSpaceFloor <= 0 {
		return ""
	}
	after := s.ctx.FreeSpace - s.cand.Size
	if after >= s.ctx.Settings.FreeSpaceFloor {
		return ""
	}
	where := s.ctx.Location
	if where == "" {
		where = "the library disk"
	}
	return fmt.Sprintf("Only %s would be left on %s; the floor is %s", FormatBytes(max(after, 0)), where, FormatBytes(s.ctx.Settings.FreeSpaceFloor))
}

// checkUpgradesPaused holds a release that would replace the title's file
// while the disk is filling up (F18). Only real upgrades are held: one the
// other specs refuse anyway gets no second reason.
func checkUpgradesPaused(s *evalState) string {
	e := s.item.Existing
	if !s.ctx.Disk.PauseUpgrades || e == nil || !s.allowed || !s.ctx.Profile.UpgradeAllowed || CutoffMet(s.ctx.Profile, e) {
		return ""
	}
	if !isUpgradeAt(s.ctx.Profile, e, candidateAt(s), s.score, s.rev, s.parsed.ReleaseGroup, s.item.IsAnime(), s.ctx.Settings.PropersAndRepacks) ||
		guessedOverKnown(s, e) {
		return ""
	}
	if s.ctx.Disk.Why == "" {
		return "Upgrades are paused while the disk fills up; titles with no file are still grabbed"
	}
	return fmt.Sprintf("Upgrades are paused while the disk fills up (%s); titles with no file are still grabbed", s.ctx.Disk.Why)
}

// FormatBytes renders sizes the way the UI does: "11.2 GB".
func FormatBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
