package naming

import (
	"fmt"
	"regexp"
	"strings"
)

// PathOptions control how a rendered pattern becomes real file names.
type PathOptions struct {
	// Colon is how ":" in titles is replaced: dash ("-"), spaceDash (" - ")
	// or delete.
	Colon string
	// Dots replaces spaces with dots in the file name (not folders).
	Dots bool
}

// FilmTokens lists the tokens the film renamer understands, for the
// token chips and validation.
var FilmTokens = []string{
	"Movie Title", "Movie CleanTitle", "Movie TitleThe", "Release Year", "Year", "Quality Full", "Quality Title",
	"Edition Tags", "Release Group", "MediaInfo VideoCodec", "MediaInfo AudioCodec", "MediaInfo VideoDynamicRange",
	"Custom Formats", "ImdbId", "TmdbId",
}

// Film holds what the renamer knows about an imported film file.
type Film struct {
	Title        string
	Year         int
	Quality      string // e.g. "Bluray-1080p"
	Proper       bool
	Edition      string
	ReleaseGroup string
	VideoCodec   string
	AudioCodec   string
	HDR          string
	Formats      []string // custom formats included when renaming
	IMDbID       string
	TMDbID       int
}

// FilmValues maps a film to template tokens.
func FilmValues(f Film) Values {
	full := f.Quality
	if f.Proper {
		full += " Proper"
	}
	the := f.Title
	if strings.HasPrefix(strings.ToLower(the), "the ") {
		the = the[4:] + ", The"
	}
	v := Values{
		"Movie Title": f.Title, "Movie CleanTitle": cleanTitleToken(f.Title), "Movie TitleThe": the,
		"Quality Full": full, "Quality Title": f.Quality, "Edition Tags": f.Edition,
		"Release Group": f.ReleaseGroup, "MediaInfo VideoCodec": f.VideoCodec, "MediaInfo AudioCodec": f.AudioCodec,
		"MediaInfo VideoDynamicRange": f.HDR, "Custom Formats": strings.Join(f.Formats, " "), "ImdbId": f.IMDbID,
		"TmdbId": "",
	}
	if f.Year > 0 {
		v["Release Year"] = f.Year
		v["Year"] = f.Year
	} else {
		v["Release Year"] = ""
		v["Year"] = ""
	}
	if f.TMDbID > 0 {
		v["TmdbId"] = fmt.Sprint(f.TMDbID)
	}
	return v
}

func cleanTitleToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == ' ' || r == '-' || r == '.' || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') || ('0' <= r && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

var (
	emptyBrackets = regexp.MustCompile(`\s*(\(\s*\)|\[\s*\]|\{\s*\})`)
	multiSpace    = regexp.MustCompile(`\s{2,}`)
	illegal       = strings.NewReplacer(`\`, "", `/`, "", `*`, "", `?`, "", `"`, "'", `<`, "", `>`, "", `|`, "")
	unknownToken  = regexp.MustCompile(`\{[^{}]*\}`)
)

// CleanSegment makes one path segment safe on every filesystem the media
// servers use: no reserved characters, no trailing dots or spaces.
func CleanSegment(s string, colon string) string {
	switch colon {
	case "dash":
		s = strings.ReplaceAll(s, ":", "-")
	case "delete":
		s = strings.ReplaceAll(s, ":", "")
	default: // spaceDash: "Title: Subtitle" → "Title - Subtitle"
		s = strings.ReplaceAll(s, ": ", " - ")
		s = strings.ReplaceAll(s, ":", "-")
	}
	s = illegal.Replace(s)
	s = emptyBrackets.ReplaceAllString(s, "")
	s = multiSpace.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	s = strings.TrimRight(s, ". ")
	s = strings.TrimLeft(s, " -")
	return s
}

// RenderPath renders a pattern into a relative path made of clean segments
// (separated by "/"). Tokens with no value disappear, along with brackets
// left empty.
func RenderPath(pattern string, v Values, o PathOptions) string {
	segs := strings.Split(pattern, "/")
	out := make([]string, 0, len(segs))
	for i, seg := range segs {
		r := Render(seg, v)
		r = unknownToken.ReplaceAllString(r, "")
		r = CleanSegment(r, o.Colon)
		if o.Dots && i == len(segs)-1 {
			r = strings.ReplaceAll(r, " ", ".")
			r = strings.ReplaceAll(r, ".-.", ".")
		}
		if r != "" {
			out = append(out, r)
		}
	}
	return strings.Join(out, "/")
}

// FilmFolder renders the folder part of a film pattern (everything before
// the last "/"), or, for a pattern without a folder, "Title (Year)".
func FilmFolder(pattern string, v Values, o PathOptions) string {
	if i := strings.LastIndex(pattern, "/"); i >= 0 {
		o.Dots = false
		return RenderPath(pattern[:i], v, o)
	}
	return RenderPath("{Movie Title} ({Release Year})", v, PathOptions{Colon: o.Colon})
}

// FilmFile renders the file-name part of a film pattern (no extension).
func FilmFile(pattern string, v Values, o PathOptions) string {
	if i := strings.LastIndex(pattern, "/"); i >= 0 {
		pattern = pattern[i+1:]
	}
	return RenderPath(pattern, v, o)
}

// UnknownTokens lists tokens in pattern that aren't in known.
func UnknownTokens(pattern string, known []string) []string {
	set := map[string]bool{}
	for _, k := range known {
		set[strings.ToLower(k)] = true
	}
	var out []string
	for _, m := range unknownToken.FindAllString(pattern, -1) {
		name, _, _ := strings.Cut(strings.Trim(m, "{}"), ":")
		if !set[strings.ToLower(strings.TrimSpace(name))] {
			out = append(out, m)
		}
	}
	return out
}
