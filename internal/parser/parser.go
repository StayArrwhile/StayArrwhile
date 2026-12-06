// Package parser turns release and file names into structured facts:
// title, year, edition, season and episodes, quality, languages, release
// group and format details. It never panics and never does I/O.
//
// The patterns are ported from Sonarr's and Radarr's parsers (GPL-3.0,
// © Sonarr and Radarr contributors). See testdata/parser/README.md.
package parser

import (
	"slices"
	"strconv"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// Release is a parsed release title.
type Release struct {
	Raw string `json:"raw"`

	// Identity.
	Title   string `json:"title"`
	Year    int    `json:"year,omitempty"`
	Edition string `json:"edition,omitempty"`
	IMDbID  string `json:"imdbId,omitempty"`
	TMDbID  int    `json:"tmdbId,omitempty"`

	// Series fields (Kind == "episode" or "season").
	Kind             string `json:"kind"` // film | episode | season | daily | unknown
	Season           int    `json:"season,omitempty"`
	Seasons          []int  `json:"seasons,omitempty"`
	Episodes         []int  `json:"episodes,omitempty"`
	AbsoluteEpisodes []int  `json:"absoluteEpisodes,omitempty"`
	AirDate          string `json:"airDate,omitempty"`
	IsSeasonPack     bool   `json:"isSeasonPack,omitempty"`
	IsMultiSeason    bool   `json:"isMultiSeason,omitempty"`
	IsPartialSeason  bool   `json:"isPartialSeason,omitempty"`
	Special          bool   `json:"special,omitempty"`
	SubGroup         string `json:"subGroup,omitempty"`

	// Music fields (Kind == "album" or "discography"; phase 8). Title is
	// the album.
	Artist        string `json:"artist,omitempty"`
	Album         string `json:"album,omitempty"`
	IsDiscography bool   `json:"isDiscography,omitempty"`
	BitDepth      int    `json:"bitDepth,omitempty"`
	SampleRate    int    `json:"sampleRate,omitempty"`  // Hz
	AudioSource   string `json:"audioSource,omitempty"` // web | cd | vinyl | sacd | cassette | dvd | bluray

	// Quality and format.
	Quality       QualityResult `json:"quality"`
	VideoCodec    string        `json:"videoCodec,omitempty"`
	AudioCodec    string        `json:"audioCodec,omitempty"`
	AudioChannels string        `json:"audioChannels,omitempty"`
	Atmos         bool          `json:"atmos,omitempty"`
	HDR           []string      `json:"hdr,omitempty"`
	Streaming     string        `json:"streaming,omitempty"`

	// Release info.
	Languages    []string `json:"languages"`
	Multi        bool     `json:"multi,omitempty"`
	ReleaseGroup string   `json:"releaseGroup,omitempty"`
	Hash         string   `json:"hash,omitempty"`
	Flags        Flags    `json:"flags"`

	// releaseTokens is the part of an episode name after the numbering,
	// where Sonarr looks for languages.
	releaseTokens string
}

// QualityName is the quality's display name, e.g. "Bluray-1080p".
func (r Release) QualityName() string { return r.Quality.Quality.Name }

var (
	simpleReleaseTitle = mustRe(`\s*(?:[<>?*|])`)
	reportImdbRe       = mustRe(`(?<imdbid>tt\d{7,8})`)
	reportTmdbRe       = mustRe(`tmdb(id)?-(?<tmdbid>\d+)`)
	sixDigitAirDateRe  = mustRe(`(?<=[_.-])(?<airdate>(?<!\d)(?<airyear>[1-9]\d{1})(?<airmonth>[0-1][0-9])(?<airday>[0-3][0-9]))(?=[_.-])`)
	rejectHashedRe     = []re{
		mustRe(`^[0-9a-zA-Z]{32}`),
		mustRe(`^[a-z0-9]{24}$`),
		mustRe(`^[A-Z]{11}\d{3}$`),
		mustRe(`^[a-z]{12}\d{3}$`),
		mustRe(`^Backup_\d{5,}S\d{2}-\d{2}$`),
		mustRe(`^123$`),
		mustRe(`^abc$`),
		mustRe(`^b00bs$`),
		mustRe(`^[0-9a-f]{40}$`),
	}
	// Titles that are only a number or junk are not releases.
	rejectJunkRe = mustRe(`^(?:\W+|\d+)$`)
)

// Radarr's EditionRegex, which its title patterns splice in.
const editionPattern = `\(?\b(?<edition>(((Recut.|Extended.|Ultimate.)?(Director.?s|Collector.?s|Theatrical|Ultimate|Extended|Despecialized|(Special|Rouge|Final|Assembly|Imperial|Diamond|Signature|Hunter|Rekall)(?=(.(Cut|Edition|Version)))|\d{2,3}(th)?.Anniversary)(?:.(Cut|Edition|Version))?(.(Extended|Uncensored|Remastered|Unrated|Uncut|Open.?Matte|IMAX|Fan.?Edit))?|((Uncensored|Remastered|Unrated|Uncut|Open?.Matte|IMAX|Fan.?Edit|Restored|((2|3|4)in1))))))\b\)?`

var (
	// Radarr's SimpleTitleRegex (films; episodes use Sonarr's).
	filmSimpleTitleRe = mustRe(`(?:(480|540|576|720|1080|2160)[ip]|[xh][\W_]?26[45]|DD\W?5\W1|[<>?*]|848x480|1280x720|1920x1080|3840x2160|4096x2160|(8|10)b(it)?|10-bit)\s*?(?![a-b0-9])`)
	reportEditionRe   = mustRe(`^.+?` + editionPattern)
	filmReversedRe    = mustRe(`(?:^|[-._ ])(p027|p0801)[-._ ]`, true)
	// "A.K.A." becomes " AKA " before the title is split.
	normalizeAKARe = mustRe(`[ ]+(?:A\.K\.A\.)[ ]+`)
	// When the year comes first ("(1995) Movie Name"); Radarr uses it for
	// folder names, StayArrwhile as a last resort.
	movieTitleFolderRe = mustRe(`^(?:(?:[-_\W](?<![)!]))*(?<year>(19|20)\d{2}(?!p|i|\d+|\W\d+)))+(\W+|_|$)(?<title>.+?)?$`, true)
)

// Movie title patterns, ported from Radarr's ReportMovieTitleRegex (first match wins).
var movieTitleRes = []re{
	// Anime [Subgroup] with year explicitly in parentheses, e.g. [Sub] Title 1993 (1993) [VHS]
	mustRe(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)\s*\((?<year>(1(8|9)|20)\d{2})\).*?(?<hash>\[\w{8}\])?(?:$|\.)`),
	// Anime [Subgroup] and Year
	mustRe(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|x|\d+|\]|\W\d+)))+.*?(?<hash>\[\w{8}\])?(?:$|\.)`),
	// Anime [Subgroup] no year, versioned title, hash
	mustRe(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)((v)(?:\d{1,2})(?:([-_. ])))(\[.*)?(?:[\[(][^])])?.*?(?<hash>\[\w{8}\])(?:$|\.)`),
	// Anime [Subgroup] no year, info in double sets of brackets, hash
	mustRe(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)(\[.*).*?(?<hash>\[\w{8}\])(?:$|\.)`),
	// Anime [Subgroup] no year, info in parentheses or brackets, hash
	mustRe(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+)(?:[\[(][^])]).*?(?<hash>\[\w{8}\])(?:$|\.)`),
	// Some german or french tracker formats (missing year, ...) (Only applies to german and TrueFrench releases)
	mustRe(`^(?<title>(?![(\[]).+?)((\W|_))(` + editionPattern + `.{1,3})?(?:(?<!(19|20)\d{2}.*?)(?<!(?:Good|The)[_ .-])(German|TrueFrench))(.+?)(?=((19|20)\d{2}|$))(?<year>(19|20)\d{2}(?!p|i|\d+|\]|\W\d+))?(\W+|_|$)(?!\\)`),
	// Special, Despecialized, etc. Edition Movies, e.g: Mission.Impossible.3.Special.Edition.2011
	mustRe(`^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*` + editionPattern + `.{1,3}(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\]|\W\d+)))+(\W+|_|$)(?!\\)`),
	// Normal movie format, e.g: Mission.Impossible.3.2011
	mustRe(`^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|(1(8|9)|20)\d{2}|\]|\W(1(8|9)|20)\d{2})))+(\W+|_|$)(?!\\)`),
	// PassThePopcorn Torrent names: Star.Wars[PassThePopcorn]
	mustRe(`^(?<title>.+?)?(?:(?:[-_\W](?<![()\[!]))*(?<year>(\[\w *\])))+(\W+|_|$)(?!\\)`),
	// That did not work? Maybe some tool uses [] for years. Who would do that?
	mustRe(`^(?<title>(?![(\[]).+?)?(?:(?:[-_\W](?<![)!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\W\d+)))+(\W+|_|$)(?!\\)`),
	// As a last resort for movies that have ( or [ in their title.
	mustRe(`^(?<title>.+?)?(?:(?:[-_\W](?<![)\[!]))*(?<year>(1(8|9)|20)\d{2}(?!p|i|\d+|\]|\W\d+)))+(\W+|_|$)(?!\\)`),
}

// Movie titles that look like years or need a rule of their own.
var (
	movieTitleNoYearRe = []re{
		// Anime [Subgroup] no year, hash or info in brackets
		mustRe(`^(?:\[(?<subgroup>.+?)\][-_. ]?)(?<title>(?![(\[]).+?)(?:[-_. ]*(?:[\[(]|\b(?:480|576|720|1080|2160)[pi]\b)).*?(?<hash>\[\w{8}\])?(?:$|\.)`),
	}
	movieTitleStopRe = mustRe(`(?:[-_. ](?:(?:480|540|576|720|1080|2160)[pi]|4k|uhd|bluray|blu-ray|bdrip|brrip|web-?dl|webrip|web|hdtv|dvdrip|dvd|remux|x26[45]|h\.?26[45]|hevc|xvid|proper|repack|internal|multi|french|german|truefrench|ita|complete|nordic|dts|ac3|aac)\b)`)
)

// ValidateBeforeParsing rejects hashed or junk names that can't be releases.
func ValidateBeforeParsing(title string) bool {
	t := strings.TrimSpace(title)
	if t == "" || rejectJunkRe.is(t) {
		return false
	}
	for _, r := range rejectHashedRe {
		if r.is(t) {
			return false
		}
	}
	return true
}

func preClean(title string) string {
	t := strings.TrimSpace(title)
	t = RemoveFileExtension(t)
	t = websitePrefixRe.replace(t, "")
	t = websitePostfixRe.replace(t, "")
	t = cleanTorrentSuffixRe.replace(t, "")
	return strings.TrimSpace(t)
}

// Parse parses a release title. It tries episode patterns first, then
// film patterns; Kind says which matched.
func Parse(title string) Release {
	r, _ := parse(title, true, true)
	return r
}

// ParseFilm parses a title known to be a film release.
func ParseFilm(title string) Release {
	r, _ := parse(title, false, true)
	return r
}

// ParseEpisode parses a title known to be a TV release.
func ParseEpisode(title string) Release {
	r, _ := parse(title, true, false)
	return r
}

func parse(title string, tryTV, tryFilm bool) (r Release, matched bool) {
	defer func() {
		// The parser must never take a search down. A panic in a pattern
		// (it shouldn't happen) degrades to "unknown".
		if v := recover(); v != nil {
			r = Release{Raw: title, Kind: "unknown", Languages: []string{LangUnknown}}
			matched = false
		}
	}()

	r = Release{Raw: title, Kind: "unknown"}
	if len(title) > 1024 {
		title = title[:1024]
	}
	title = NormalizeText(title)
	clean := preClean(title)
	r.Quality = ParseQuality(title)
	r.Languages = ParseLanguages(simpleReleaseTitle.replace(title, ""))
	r.Multi = IsMulti(title)
	r.ReleaseGroup = ParseReleaseGroup(title)
	r.Hash = ParseHash(title)
	r.VideoCodec = parseVideoCodec(title)
	r.AudioCodec, r.AudioChannels, r.Atmos = parseAudio(title)
	r.HDR = parseHDR(title)
	r.Streaming = parseStreaming(title)
	r.Flags = parseFlags(title)
	if m := reportImdbRe.find(title); m.ok() {
		r.IMDbID = m.group("imdbid")
	}
	if m := reportTmdbRe.find(title); m.ok() {
		r.TMDbID, _ = strconv.Atoi(m.group("tmdbid"))
	}
	if !ValidateBeforeParsing(clean) {
		return r, false
	}

	defer func() {
		episode := r.Kind == "episode" || r.Kind == "daily" || r.Kind == "season" || (r.Kind == "unknown" && tryTV && !tryFilm)
		// What the name says was done to the picture, read as the title
		// page reads it (Altered): an episode's frame rate isn't read.
		r.Flags.Upscaled, r.Flags.Interpolated = Altered(title, episode)
		switch {
		case episode:
			// Sonarr: group from the release title, languages from the
			// part after the episode numbering.
			r.Quality = ParseEpisodeQuality(title)
			r.ReleaseGroup = ParseEpisodeReleaseGroup(title)
			if r.SubGroup != "" {
				r.ReleaseGroup = r.SubGroup
			}
			if matched {
				// The episode title is masked, as a film's is, so its words
				// aren't read as languages or a sample (audit R1-5).
				masked := maskEpisodeTitle(r.releaseTokens)
				r.Languages = ParseEpisodeLanguages(masked)
				if masked != r.releaseTokens && r.Flags.Sample {
					r.Flags.Sample = sampleRe.is(strings.Replace(title, r.releaseTokens, masked, 1))
				}
			} else {
				r.Languages = ParseEpisodeLanguages(title)
			}
		case matched && r.Title != "":
			// Radarr: the film title is masked ("A.Movie") so title words
			// aren't read as tags, then the group is masked ("RlsGrp").
			simple := simpleReleaseTitle.replace(title, "")
			masked := maskTitle(simple, r.Title)
			head := "" // the title without its last word
			if i := strings.LastIndex(r.Title, " "); i > 0 {
				head = r.Title[:i]
			}
			if masked != simple && r.Year > 0 && (properRe.is(head) || repackRe.is(head) || realRe.is(head)) {
				// StayArrwhile's own: a word of the title ("The Proper
				// Film", "REAL STEEL") isn't a proper or a REAL. Only a
				// title the year ends is trusted for this, and not its last
				// word, which is a tag the year follows ("Film.PROPER.2024").
				r.Quality.Revision = parseRevision(masked, strings.TrimSpace(strings.ReplaceAll(masked, "_", " ")), filmQuality)
			}
			if r.Edition == "" {
				if m := reportEditionRe.find(masked); m.ok() {
					r.Edition = strings.ReplaceAll(m.group("edition"), ".", " ")
				}
			}
			r.ReleaseGroup = ParseReleaseGroup(masked)
			if r.SubGroup != "" {
				r.ReleaseGroup = r.SubGroup
			}
			if r.ReleaseGroup != "" {
				masked = strings.ReplaceAll(masked, r.ReleaseGroup, "RlsGrp")
			}
			r.Languages = ParseLanguages(masked)
		}
	}()
	switch {
	case tryTV && !tryFilm:
		return r, parseEpisodeInto(&r, clean)
	case tryFilm && !tryTV:
		return r, parseFilmInto(&r, clean)
	}
	// Unknown kind: names with a clear TV marker try episode patterns
	// first; everything else is read as a film, then as TV.
	if tvMarkerRe.is(clean) && parseEpisodeInto(&r, clean) {
		return r, true
	}
	if parseFilmInto(&r, clean) {
		return r, true
	}
	return r, parseEpisodeInto(&r, clean)
}

// parseFilmInto ports Radarr's ParseMovieTitle and ParseMovieMatchCollection.
// The edition, when the pattern didn't capture one, is read later from the
// masked release title (see parse).
// keepTitleNumber is item 116: in a folder name like "Pokémon the Movie
// 2000 (1999)" or "Blade Runner 2049 (2017)", the year in brackets is the
// year, and the number before it belongs to the title. The film patterns
// took that number for the year's place and cut it off. When the year
// found is in brackets and the words before the brackets are the title
// plus one number, the number stays.
func keepTitleNumber(simple, name string, year int) string {
	if year == 0 {
		return name
	}
	i := strings.Index(simple, "("+strconv.Itoa(year)+")")
	if i <= 0 {
		return name
	}
	before := movieName(strings.TrimRight(simple[:i], " ._-"))
	if len(before) <= len(name) || !strings.EqualFold(before[:len(name)], name) {
		return name
	}
	rest := strings.TrimSpace(before[len(name):])
	if rest == "" || len(rest) > 4 || strings.Trim(rest, "0123456789") != "" {
		return name
	}
	return before
}

func parseFilmInto(r *Release, clean string) bool {
	title := clean
	if filmReversedRe.is(title) {
		base := []rune(RemoveFileExtension(title))
		slices.Reverse(base)
		title = string(base) + string([]rune(title)[len(base):])
	}
	releaseTitle := strings.Trim(RemoveFileExtension(title), "-_")
	releaseTitle = strings.NewReplacer("【", "[", "】", "]").Replace(releaseTitle)

	simple := filmSimpleTitleRe.replace(releaseTitle, "")
	simple = websitePrefixRe.replace(simple, "")
	simple = websitePostfixRe.replace(simple, "")
	simple = cleanTorrentSuffixRe.replace(simple, "")
	if m := cleanQualityBracketsRe.find(simple); m.ok() && filmQuality.qualityName(m.String()).ID != 0 {
		simple = simple[:m.index()] + simple[m.index()+m.length():]
	}

	for _, rx := range append(slices.Clip(movieTitleRes), movieTitleFolderRe) {
		m := rx.find(simple)
		if !m.ok() || !m.has("title") || m.group("title") == "(" {
			continue
		}
		name := movieName(m.group("title"))
		if name == "" {
			continue
		}
		r.Kind = "film"
		r.Year, _ = strconv.Atoi(m.group("year"))
		r.Title = keepTitleNumber(simple, name, r.Year)
		r.SubGroup = m.group("subgroup")
		r.Edition = strings.ReplaceAll(m.group("edition"), ".", " ")
		if h := strings.Trim(m.group("hash"), "[]"); h != "" {
			r.Hash = h
		}
		return true
	}
	// No year: take the words before the first quality or format token.
	for _, rx := range movieTitleNoYearRe {
		if m := rx.find(simple); m.ok() {
			if name := movieName(m.group("title")); name != "" {
				r.Kind, r.Title, r.SubGroup = "film", name, m.group("subgroup")
				return true
			}
		}
	}
	if m := movieTitleStopRe.find(simple); m.ok() && m.index() > 0 {
		if name := movieName(simple[:m.index()]); name != "" {
			r.Kind, r.Title = "film", name
			r.Edition = ParseEdition(simple[m.index():])
			return true
		}
	}
	return false
}

// movieName turns the captured title into words, keeping acronyms such as
// U.N.C.L.E. intact (Radarr's rule).
func movieName(title string) string {
	title = strings.ReplaceAll(title, "_", " ")
	title = normalizeAKARe.replace(title, " AKA ")
	title = requestInfoRe.replace(title, "")
	title = strings.Trim(title, " ")
	parts := strings.Split(title, ".")
	var b strings.Builder
	previousAcronym := false
	isInt := func(s string) bool { _, err := strconv.Atoi(s); return err == nil }
	for n, part := range parts {
		next := ""
		if n+1 < len(parts) {
			next = parts[n+1]
		}
		lower := strings.ToLower(part)
		switch {
		case len([]rune(part)) == 1 && lower != "a" && !isInt(part) &&
			(previousAcronym || n < len(parts)-1) &&
			(previousAcronym || len([]rune(next)) != 1 || !isInt(next)):
			b.WriteString(part + ".")
			previousAcronym = true
		case lower == "a" && (previousAcronym || len([]rune(next)) == 1):
			b.WriteString(part + ".")
			previousAcronym = true
		case lower == "dr":
			b.WriteString(part + ".")
			previousAcronym = true
		default:
			if previousAcronym {
				b.WriteString(" ")
				previousAcronym = false
			}
			b.WriteString(part + " ")
		}
	}
	name := NormalizeSpaces(strings.Trim(b.String(), " "))
	name = strings.Trim(name, " -")
	return name
}

// Year returns q's year or 0.
func yearOf(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1800 || n > 2100 {
		return 0
	}
	return n
}

// QualityOf is a shortcut used by importers: the quality of a file name.
func QualityOf(name string) quality.Quality { return ParseQuality(name).Quality }
