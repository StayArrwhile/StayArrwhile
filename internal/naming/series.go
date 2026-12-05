package naming

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// SeriesTokens lists the tokens the episode renamer understands.
var SeriesTokens = []string{
	"Series Title", "Series TitleYear", "Series CleanTitle", "Series TitleThe", "Year", "season", "episode",
	"Episode Title", "Episode CleanTitle", "Air-Date", "Air Date", "absolute", "Quality Full", "Quality Title",
	"Release Group", "MediaInfo VideoCodec", "MediaInfo AudioCodec", "MediaInfo VideoDynamicRange", "Custom Formats",
	"TvdbId", "TmdbId", "ImdbId",
}

// Multi-episode styles (Sonarr's names).
const (
	MultiExtend        = "extend"        // S02E05-06
	MultiDuplicate     = "duplicate"     // S02E05.S02E06
	MultiRepeat        = "repeat"        // S02E05E06
	MultiScene         = "scene"         // S02E05-E06
	MultiRange         = "range"         // S02E05-06 (first and last only)
	MultiPrefixedRange = "prefixedRange" // S02E05-E06 (first and last only)
)

// MultiStyles lists the styles for validation and the settings select.
var MultiStyles = []string{MultiPrefixedRange, MultiExtend, MultiDuplicate, MultiRepeat, MultiScene, MultiRange}

// Episode holds what the renamer knows about an imported episode file.
type Episode struct {
	SeriesTitle  string
	Year         int
	Season       int
	Episodes     []int    // one, or several for a multi-episode file
	Titles       []string // episode titles, same order
	AirDate      string   // YYYY-MM-DD (daily)
	Absolute     []int    // anime
	Quality      string
	Proper       bool
	ReleaseGroup string
	VideoCodec   string
	AudioCodec   string
	HDR          string
	Formats      []string
	TVDbID       int
	TMDbID       int
	IMDbID       string
}

// EpisodeValues maps an episode to template tokens.
func EpisodeValues(e Episode) Values {
	full := e.Quality
	if e.Proper {
		full += " Proper"
	}
	the := e.SeriesTitle
	if strings.HasPrefix(strings.ToLower(the), "the ") {
		the = the[4:] + ", The"
	}
	titleYear := e.SeriesTitle
	if e.Year > 0 && !strings.HasSuffix(titleYear, fmt.Sprintf("(%d)", e.Year)) {
		titleYear = fmt.Sprintf("%s (%d)", e.SeriesTitle, e.Year)
	}
	v := Values{
		"Series Title": e.SeriesTitle, "Series TitleYear": titleYear, "Series CleanTitle": cleanTitleToken(e.SeriesTitle),
		"Series TitleThe": the, "season": e.Season, "Episode Title": episodeTitles(e.Titles), "Series Year": "",
		"Episode CleanTitle": cleanTitleToken(episodeTitles(e.Titles)), "Quality Full": full, "Quality Title": e.Quality,
		"Release Group": e.ReleaseGroup, "MediaInfo VideoCodec": e.VideoCodec, "MediaInfo AudioCodec": e.AudioCodec,
		"MediaInfo VideoDynamicRange": e.HDR, "Custom Formats": strings.Join(e.Formats, " "), "ImdbId": e.IMDbID,
		"Air-Date": e.AirDate, "Air Date": strings.ReplaceAll(e.AirDate, "-", " "), "TvdbId": "", "TmdbId": "",
	}
	if e.Year > 0 {
		v["Year"] = e.Year
		v["Series Year"] = e.Year // Sonarr's name for it
	} else {
		v["Year"] = ""
	}
	if len(e.Episodes) > 0 {
		v["episode"] = e.Episodes[0]
	}
	if len(e.Absolute) > 0 {
		v["absolute"] = e.Absolute[0]
	}
	if e.TVDbID > 0 {
		v["TvdbId"] = strconv.Itoa(e.TVDbID)
	}
	if e.TMDbID > 0 {
		v["TmdbId"] = strconv.Itoa(e.TMDbID)
	}
	return v
}

// episodeTitles joins titles; "Part 1"/"Part 2" of one title collapse.
func episodeTitles(ts []string) string {
	var out []string
	for _, t := range ts {
		if t != "" && !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return strings.Join(out, " + ")
}

var (
	seasonEpisodeRe = regexp.MustCompile(`(?i)(S)\{season(:0+)?\}(E)\{episode(:0+)?\}`)
	xEpisodeRe      = regexp.MustCompile(`(?i)\{season(:0+)?\}(x)\{episode(:0+)?\}`)
	absoluteRe      = regexp.MustCompile(`(?i)\{absolute(:0+)?\}`)
)

func pad(n int, format string) string {
	if w := len(strings.TrimPrefix(format, ":")); w > 0 {
		return fmt.Sprintf("%0*d", w, n)
	}
	return strconv.Itoa(n)
}

// expandMulti rewrites the episode token of a pattern for a multi-episode
// file, in the chosen style, before the normal rendering.
func expandMulti(pattern string, e Episode, style string) string {
	eps := slices.Clone(e.Episodes)
	slices.Sort(eps)
	if len(eps) > 1 {
		pattern = seasonEpisodeRe.ReplaceAllStringFunc(pattern, func(m string) string {
			g := seasonEpisodeRe.FindStringSubmatch(m)
			s, ep := g[1], g[3]
			sf, ef := g[2], g[4]
			first := s + pad(e.Season, sf) + ep + pad(eps[0], ef)
			last := eps[len(eps)-1]
			switch style {
			case MultiExtend:
				parts := []string{first}
				for _, x := range eps[1:] {
					parts = append(parts, pad(x, ef))
				}
				return strings.Join(parts, "-")
			case MultiDuplicate:
				parts := []string{first}
				for _, x := range eps[1:] {
					parts = append(parts, s+pad(e.Season, sf)+ep+pad(x, ef))
				}
				return strings.Join(parts, ".")
			case MultiRepeat:
				out := first
				for _, x := range eps[1:] {
					out += ep + pad(x, ef)
				}
				return out
			case MultiScene:
				parts := []string{first}
				for _, x := range eps[1:] {
					parts = append(parts, ep+pad(x, ef))
				}
				return strings.Join(parts, "-")
			case MultiRange:
				return first + "-" + pad(last, ef)
			default: // prefixedRange
				return first + "-" + ep + pad(last, ef)
			}
		})
		pattern = xEpisodeRe.ReplaceAllStringFunc(pattern, func(m string) string {
			g := xEpisodeRe.FindStringSubmatch(m)
			out := pad(e.Season, g[1]) + g[2] + pad(eps[0], g[3])
			for _, x := range eps[1:] {
				out += "-" + pad(x, g[3])
			}
			return out
		})
	}
	if len(e.Absolute) > 1 {
		abs := slices.Clone(e.Absolute)
		slices.Sort(abs)
		pattern = absoluteRe.ReplaceAllStringFunc(pattern, func(m string) string {
			f := absoluteRe.FindStringSubmatch(m)[1]
			return pad(abs[0], f) + "-" + pad(abs[len(abs)-1], f)
		})
	}
	return pattern
}

// SeriesFolder renders the series folder (the pattern's first segment), or
// "Title (Year)" for a pattern without folders.
func SeriesFolder(pattern string, v Values, o PathOptions) string {
	segs := strings.Split(pattern, "/")
	o.Dots = false
	if len(segs) > 1 {
		if f := RenderPath(segs[0], v, o); f != "" {
			return f
		}
	}
	return RenderPath("{Series Title} ({Year})", v, PathOptions{Colon: o.Colon})
}

// EpisodePath renders the path of an episode file inside the series
// folder (season folder and file name, no extension). Specials go in
// "Specials"; seasonFolder false puts files straight in the series folder.
func EpisodePath(pattern string, e Episode, style string, seasonFolder bool, o PathOptions) string {
	segs := strings.Split(pattern, "/")
	file := segs[len(segs)-1]
	var middle []string
	if len(segs) > 2 {
		middle = segs[1 : len(segs)-1]
	}
	v := EpisodeValues(e)
	name := RenderPath(expandMulti(file, e, style), v, o)
	if !seasonFolder || len(middle) == 0 {
		return name
	}
	o.Dots = false
	folder := RenderPath(strings.Join(middle, "/"), v, o)
	if e.Season == 0 {
		folder = "Specials"
	}
	return folder + "/" + name
}

// Preview episodes from the fixtures (all invented).
var (
	SampleEpisode = Episode{SeriesTitle: "Undertow", Year: 2025, Season: 2, Episodes: []int{4}, Titles: []string{"Harbour Lights"},
		Quality: "WEBDL-1080p", ReleaseGroup: "NTb", AirDate: "2026-11-13"}
	SampleMulti = Episode{SeriesTitle: "Paper Planets", Year: 2026, Season: 1, Episodes: []int{6, 7, 8},
		Titles: []string{"Crosswind", "Updraft", "Landfall"}, Quality: "HDTV-720p", ReleaseGroup: "FGT"}
	SampleDaily = Episode{SeriesTitle: "The Evening Tide", Year: 2019, Season: 2026, Episodes: []int{231},
		Titles: []string{"Harbour Lights Special"}, AirDate: "2026-11-20", Quality: "WEBDL-1080p"}
	SampleAnime = Episode{SeriesTitle: "Kite Runner Hana", Year: 2024, Season: 1, Episodes: []int{7}, Absolute: []int{7},
		Titles: []string{"The Long Gust"}, Quality: "HDTV-1080p", ReleaseGroup: "SubsPlease"}
)
