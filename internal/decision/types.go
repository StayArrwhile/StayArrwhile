// Package decision evaluates candidate releases against an item's quality
// profile, custom formats, delay profile and the library's state. Every
// spec runs and every reason is kept, so the manual search can show why a
// release was rejected in plain words. The package is pure: callers pass
// in everything it needs, and it never does I/O.
package decision

import (
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Protocol of a release.
type Protocol string

// Protocols.
const (
	Torrent Protocol = "torrent"
	Usenet  Protocol = "usenet"
)

// QualityDefinition sets a quality's size limits in MB per minute of
// runtime. Max 0 means unlimited.
type QualityDefinition struct {
	QualityID     int     `json:"qualityId"`
	Title         string  `json:"title"`
	MinSize       float64 `json:"minSize"`
	PreferredSize float64 `json:"preferredSize"`
	MaxSize       float64 `json:"maxSize"`
}

// ProfileItem is one rung of a profile's ladder: a single quality or a
// named group of qualities that rank equally.
type ProfileItem struct {
	ID        int    `json:"id,omitempty"` // group id (1000+) or 0 for a single quality
	Name      string `json:"name,omitempty"`
	QualityID int    `json:"qualityId,omitempty"`
	Qualities []int  `json:"qualities,omitempty"`
	Allowed   bool   `json:"allowed"`
}

// Members returns the quality IDs the item stands for.
func (i ProfileItem) Members() []int {
	if len(i.Qualities) > 0 {
		return i.Qualities
	}
	return []int{i.QualityID}
}

// Profile is a quality profile.
type Profile struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	// Kind is "film" (films and series) or "music" (phase 8).
	Kind           string `json:"kind,omitempty"`
	UpgradeAllowed bool   `json:"upgradeAllowed"`
	// Cutoff is a quality ID or a group ID.
	Cutoff                int           `json:"cutoff"`
	Items                 []ProfileItem `json:"items"` // worst first
	MinFormatScore        int           `json:"minFormatScore"`
	CutoffFormatScore     int           `json:"cutoffFormatScore"`
	MinUpgradeFormatScore int           `json:"minUpgradeFormatScore"`
	// Language is a language name ("english"), "original" or "any".
	Language string `json:"language"`
	// FormatScores maps custom format ID → score.
	FormatScores map[int]int `json:"formatScores"`
	// RequiredFormats must all match, or the release is rejected.
	RequiredFormats []int `json:"requiredFormats,omitempty"`
	// MinSeeders is the fewest seeders a torrent needs for this profile (0 =
	// only the indexer and Media management minimums apply).
	MinSeeders int `json:"minSeeders"`
	// Fallback is what the profile settles for once a title has waited
	// long enough (F16). It applies only where Context.FallbackOn says so.
	Fallback Fallback `json:"fallback"`
}

// Fallback is what a profile accepts for a title that has had no file for
// a while (F16): qualities below its own, and fewer seeders. The cutoff
// doesn't move, so the fallback's file is upgraded as soon as a release the
// profile itself wants turns up; and a title that has a file never uses the
// fallback, so it is never "upgraded" to a fallback quality.
type Fallback struct {
	// Allow are quality IDs accepted on top of the profile's own (the rung
	// below them, say). Empty: no lower quality.
	Allow []int `json:"allow"`
	// AfterDays is how long a title is missing before the fallback starts.
	// The autopilot counts the days; the engine only reads FallbackOn.
	AfterDays int `json:"afterDays"`
	// MinSeeders replaces the profile's torrent minimum while the fallback
	// is on, when it is lower (0 = the profile's own). The indexer's and the
	// Media management minimums still apply.
	MinSeeders int `json:"minSeeders"`
	// Suggested: the profile has no fallback of its own, and this is the one
	// SuggestFallback works out from its ladder (it follows the profile's
	// edits until the owner changes it).
	Suggested bool `json:"suggested,omitempty"`
}

// Allows reports whether the fallback accepts a quality.
func (f Fallback) Allows(qualityID int) bool {
	for _, q := range f.Allow {
		if q == qualityID {
			return true
		}
	}
	return false
}

// fallbackMinSeeders is the profile's torrent minimum with the fallback's
// floor.
func (p Profile) fallbackMinSeeders() int {
	if f := p.Fallback.MinSeeders; f > 0 && f < p.MinSeeders {
		return f
	}
	return p.MinSeeders
}

// rank returns the ladder position of a quality (higher is better) and
// whether the profile allows it. Unknown qualities rank -1.
func (p Profile) rank(qualityID int) (int, bool) {
	for i, it := range p.Items {
		for _, q := range it.Members() {
			if q == qualityID {
				return i, it.Allowed
			}
		}
	}
	return -1, false
}

// Rank is the exported form of rank.
func (p Profile) Rank(qualityID int) (int, bool) { return p.rank(qualityID) }

// cutoffRank is the ladder position of the cutoff.
func (p Profile) cutoffRank() int {
	for i, it := range p.Items {
		if it.ID != 0 && it.ID == p.Cutoff {
			return i
		}
		if it.ID == 0 && it.QualityID == p.Cutoff {
			return i
		}
	}
	// The cutoff may name a quality inside a group.
	if r, _ := p.rank(p.Cutoff); r >= 0 {
		return r
	}
	return len(p.Items) - 1
}

// CutoffName names the cutoff in plain words.
func (p Profile) CutoffName() string {
	r := p.cutoffRank()
	if r < 0 || r >= len(p.Items) {
		return ""
	}
	return itemName(p.Items[r])
}

// HighestAllowedRank is the best rung the profile allows.
func (p Profile) HighestAllowedRank() int {
	for i := len(p.Items) - 1; i >= 0; i-- {
		if p.Items[i].Allowed {
			return i
		}
	}
	return -1
}

func itemName(it ProfileItem) string {
	if it.Name != "" {
		return it.Name
	}
	if q, ok := quality.ByID(it.QualityID); ok {
		return q.Name
	}
	return "Unknown"
}

// DelayProfile holds back releases so a better one can turn up.
type DelayProfile struct {
	ID                     int           `json:"id"`
	Order                  int           `json:"order"`
	PreferredProtocol      Protocol      `json:"preferredProtocol"`
	UsenetDelay            time.Duration `json:"usenetDelay"`
	TorrentDelay           time.Duration `json:"torrentDelay"`
	BypassIfHighestQuality bool          `json:"bypassIfHighestQuality"`
	// BypassIfScoreAbove grabs at once when the CF score reaches it (0 = off).
	BypassIfScoreAbove int   `json:"bypassIfScoreAbove"`
	Tags               []int `json:"tags"`
}

// Candidate is a release offered by an indexer.
type Candidate struct {
	GUID            string    `json:"guid"`
	Title           string    `json:"title"`
	Indexer         string    `json:"indexer"`
	IndexerID       int       `json:"indexerId"`
	IndexerPriority int       `json:"indexerPriority"` // lower is preferred (default 25)
	Protocol        Protocol  `json:"protocol"`
	Size            int64     `json:"size"`
	PublishDate     time.Time `json:"publishDate"`
	Seeders         int       `json:"seeders"`
	Leechers        int       `json:"leechers"`
	Grabs           int       `json:"grabs"`
	DownloadURL     string    `json:"downloadUrl"`
	InfoURL         string    `json:"infoUrl"`
	IndexerFlags    int       `json:"indexerFlags"`
	TMDbID          int       `json:"tmdbId"`
	IMDbID          string    `json:"imdbId"`
	TVDbID          int       `json:"tvdbId,omitempty"`
	// Categories are the indexer categories (2000s films, 5000s TV).
	Categories []int `json:"categories,omitempty"`
	// Languages reported by the indexer (merged with the parsed ones).
	Languages []string `json:"languages,omitempty"`
}

// Age of the release at now.
func (c Candidate) Age(now time.Time) time.Duration {
	if c.PublishDate.IsZero() {
		return 0
	}
	return now.Sub(c.PublishDate)
}

// ExistingFile is the item's current file, if any.
type ExistingFile struct {
	QualityID int              `json:"qualityId"`
	Revision  quality.Revision `json:"revision"`
	CFScore   int              `json:"cfScore"`
	Size      int64            `json:"size"`
	Languages []string         `json:"languages"`
	Edition   string           `json:"edition"`
	// SourceGuessed: neither the file's release name nor its own name says
	// where it came from, so its quality is a guess too. A release that
	// names no source may replace only such a file (checkUpgrade).
	SourceGuessed bool `json:"sourceGuessed,omitempty"`
	// ReleaseGroup is the group whose release the file is ("" unknown): a
	// repack replaces only its own group's release.
	ReleaseGroup string `json:"releaseGroup,omitempty"`
	// Kept: a person keeps the file as it is while it doesn't fit its
	// profile (Keep this file, Import anyway, a grab by hand despite the same
	// reasons, Found on disk). It meets the cutoff and nothing is an upgrade
	// over it: only a person's Replace anyway takes a copy over it.
	Kept bool `json:"kept,omitempty"`
}

// Item is what a release is evaluated for: a film here; episodes and albums
// use the same fields with Kind set.
type Item struct {
	Kind       string   `json:"kind"` // film | episode
	ID         int64    `json:"id"`
	Title      string   `json:"title"`
	AltTitles  []string `json:"altTitles,omitempty"`
	Year       int      `json:"year"`
	TMDbID     int      `json:"tmdbId"`
	IMDbID     string   `json:"imdbId"`
	RuntimeMin int      `json:"runtimeMin"`
	// OriginalLanguage is a language name: what a profile's "original"
	// wants, and what custom formats take a release that names none to be.
	OriginalLanguage string `json:"originalLanguage"`
	// SpokenLanguages are the languages the title is spoken in, from TMDB
	// (item 174); nil when not known yet. A release that names no language
	// is judged by them and the original language.
	SpokenLanguages []string `json:"spokenLanguages,omitempty"`
	// WantedEdition, when set, must match the release's edition.
	WantedEdition string `json:"wantedEdition,omitempty"`
	// Availability: the date the film counts as released for searching.
	// Zero means "available".
	AvailableFrom time.Time     `json:"availableFrom"`
	Tags          []int         `json:"tags"`
	Existing      *ExistingFile `json:"existing,omitempty"`

	// Series (phase 4). For Kind "episode" the item is the set of episodes
	// one release covers: Title is the series, Episodes their numbers in
	// Season (Seasons for a multi-season pack), EpisodeIDs their rows.
	TVDbID          int     `json:"tvdbId,omitempty"`
	SeriesType      string  `json:"seriesType,omitempty"`
	Season          int     `json:"season,omitempty"`
	Seasons         []int   `json:"seasons,omitempty"`
	Episodes        []int   `json:"episodes,omitempty"`
	EpisodeIDs      []int64 `json:"episodeIds,omitempty"`
	Label           string  `json:"label,omitempty"` // "S02E05", "Season 2"
	AllowSeasonPack bool    `json:"allowSeasonPack,omitempty"`
	// PackOnly: the series waits for season packs; single episodes are held.
	PackOnly bool `json:"packOnly,omitempty"`
	// Unaired counts episodes of a pack's seasons that haven't aired yet.
	Unaired int `json:"unaired,omitempty"`
	// NotRequested is set when the release covers none of the episodes being
	// searched for; it names what the release is instead ("S02E04").
	NotRequested string `json:"notRequested,omitempty"`
	// Unmapped describes numbering the series doesn't have ("S09E01").
	Unmapped string `json:"unmapped,omitempty"`

	// Music (phase 8). For Kind "album" Title is the album, AltTitles its
	// releases' titles, RuntimeMin its playing time, Artist its artist.
	Artist string `json:"artist,omitempty"`
	// SameTitleYears are the years of the library's other titles of this
	// name: the artist's same-titled albums (self-titled ones, say), or
	// other films called the same (a remake). A release's year then says
	// which one it is (audit R1-6, R1-10).
	SameTitleYears []int `json:"sameTitleYears,omitempty"`
	// EditionYears, for an album, are the years its MusicBrainz releases
	// came out (the first, reissues, remasters), and SameTitleEditions the
	// same for each of the artist's same-titled albums, by its year: they
	// say whose a reissue's year is (item 158 Q-4).
	EditionYears      []int         `json:"editionYears,omitempty"`
	SameTitleEditions map[int][]int `json:"sameTitleEditions,omitempty"`
	// OtherFilms, for a film, asks TMDB for the years of the other films it
	// knows by a title (a remake, an older film of the name). The engine
	// calls it only for a release name with no year and no indexer id, which
	// is taken only when TMDB knows no other film of that title (item 149).
	// Nil when there's no TMDB to ask.
	OtherFilms       func(title string) ([]int, error) `json:"-"`
	ArtistAltNames   []string                          `json:"artistAltNames,omitempty"`
	AllowDiscography bool                              `json:"allowDiscography,omitempty"`
	TrackCount       int                               `json:"trackCount,omitempty"`
}

// IsEpisode reports whether the item is a set of episodes.
func (it Item) IsEpisode() bool { return it.Kind == "episode" }

// IsAnime reports whether the item is episodes of an anime series.
func (it Item) IsAnime() bool { return it.IsEpisode() && it.SeriesType == "anime" }

// Rejection says why a release can't be grabbed. Permanent ones won't be
// fixed by waiting.
type Rejection struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Permanent bool   `json:"permanent"`
}

// FormatMatch is a matched custom format and its score in the profile.
type FormatMatch struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Score int    `json:"score"`
}

// Decision is the verdict on one candidate.
type Decision struct {
	Candidate  Candidate        `json:"candidate"`
	Parsed     parser.Release   `json:"parsed"`
	Quality    quality.Quality  `json:"quality"`
	Revision   quality.Revision `json:"revision"`
	Languages  []string         `json:"languages"`
	Formats    []FormatMatch    `json:"formats"`
	Score      int              `json:"score"`
	Rejections []Rejection      `json:"rejections"`
	// QualityRank is the position in the profile ladder (-1 = not listed).
	QualityRank int `json:"qualityRank"`
	// PendingUntil is set when a delay profile holds the release back.
	PendingUntil time.Time `json:"pendingUntil,omitempty"`
	// Recommended marks the release the engine would grab.
	Recommended bool `json:"recommended"`
	// EpisodeIDs and Label say which episodes the release covers (series).
	EpisodeIDs []int64 `json:"episodeIds,omitempty"`
	Label      string  `json:"label,omitempty"`
	// MinSeeders is what a torrent needed (the highest of the profile's, the
	// indexer's and the Media management minimum); 0 for Usenet.
	MinSeeders int `json:"minSeeders,omitempty"`
	// Fallback is set when the profile's fallback (F16) is what lets the
	// release in: a quality the profile itself doesn't allow, or fewer
	// seeders than its own minimum.
	Fallback bool `json:"fallback,omitempty"`
	// Replace is set on a release judged as a copy to replace a file that
	// doesn't fit its profile (Context.Replace): its grab says so, and the
	// importer takes it over that file, lower quality or not.
	Replace bool `json:"replace,omitempty"`
}

// Accepted reports whether nothing rejected the release.
func (d Decision) Accepted() bool { return len(d.Rejections) == 0 }

// TemporarilyRejected reports whether every rejection may clear by itself.
func (d Decision) TemporarilyRejected() bool {
	if len(d.Rejections) == 0 {
		return false
	}
	for _, r := range d.Rejections {
		if r.Permanent {
			return false
		}
	}
	return true
}

// Has reports whether a rejection with code is present.
func (d Decision) Has(code string) bool {
	for _, r := range d.Rejections {
		if r.Code == code {
			return true
		}
	}
	return false
}
