package parser

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Episode parsing, ported from Sonarr's Parser.ParseTitle and
// ParseMatchCollection (GPL-3.0). The patterns themselves are generated
// into episode_patterns.go.

var (
	// tvMarkerRe spots names that are clearly TV, so Parse tries episode
	// patterns before film patterns only when it should.
	tvMarkerRe = mustRe(`(?:\bS\d{1,4}[-_. ]?E\d{1,5}\b|\b\d{1,2}x\d{2,3}\b|\bS\d{1,2}(?:[-_. ]|$)|\bSeasons?[-_. ]?\d{1,2}\b|\b(?:19|20)\d{2}[-_.](?:0[1-9]|1[0-2])[-_.](?:[0-2]\d|3[01])\b|\bEpisode[-_. ]\d|\bComplete[-_. ]Series\b|\[\d{2,4}\]|^\[[^\]]+\].*?[-_. ]\d{2,4}(?:v\d)?[-_. ]|\bE[Pp]?\d{2,3}\b)`)

	reversedTitleRe        = mustRe(`(?:^|[-._ ])(p027|p0801|\d{2,3}E-?\d{2}S)[-._ ]`, true)
	episodeSimpleTitleRe   = mustRe(`(?:(480|540|576|720|1080|1440|2160)[ip]|(?<![a-z0-9])[248]k(?![a-z0-9])|[xh][\W_]?26[456]|DD\W?5\W1|[<>?*]|848x480|1280x720|1920x1080|3840x2160|4096x2160|(?<![a-f0-9])(8|10)[ -]?(b(?![a-z0-9])|bit))\s*?`)
	cleanQualityBracketsRe = mustRe(`\[[a-z0-9 ._-]+\]$`)
	seriesYearRe           = mustRe(`^(?<title>.+?)[-_. ]+?[\(\[]?(?<year>\d{4})[\]\)]?`)

	shortMonths = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
		"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
	numberWords = []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine"}

	// errInvalidDate stops the pattern loop, as Sonarr's InvalidDateException does.
	errInvalidDate = errors.New("invalid air date")
)

// substitution is a regex rewrite (Sonarr's RegexReplace).
type substitution struct {
	rx   re
	with string
}

// apply rewrites in and reports whether the pattern matched.
func (s substitution) apply(in string) (string, bool) {
	if !s.rx.is(in) {
		return in, false
	}
	return s.rx.replace(in, s.with), true
}

// validEpisodeName applies Sonarr's extra pre-checks for episode names.
func validEpisodeName(title string) bool {
	lower := strings.ToLower(title)
	if strings.Contains(lower, "password") && strings.Contains(lower, "yenc") {
		return false
	}
	t := RemoveFileExtension(title)
	for _, rx := range rejectHashedEpisodeRes {
		if rx.is(t) {
			return false
		}
	}
	for _, rx := range seasonFolderRes {
		if rx.is(t) {
			return false
		}
	}
	return true
}

func parseEpisodeInto(r *Release, title string) bool {
	if !validEpisodeName(title) {
		return false
	}
	if reversedTitleRe.is(title) {
		base := []rune(RemoveFileExtension(title))
		slices.Reverse(base)
		title = string(base) + string([]rune(title)[len(base):])
	}
	releaseTitle := RemoveFileExtension(title)
	releaseTitle = strings.NewReplacer("【", "[", "】", "]").Replace(releaseTitle)
	for _, sub := range episodePreSubstitutions {
		releaseTitle, _ = sub.apply(releaseTitle)
	}

	simple := episodeSimpleTitleRe.replace(releaseTitle, "")
	simple = websitePrefixRe.replace(simple, "")
	simple = websitePostfixRe.replace(simple, "")
	simple = cleanTorrentSuffixRe.replace(simple, "")
	if m := cleanQualityBracketsRe.find(simple); m.ok() && episodeQuality.qualityName(m.String()).ID != 0 {
		simple = simple[:m.index()] + simple[m.index()+m.length():]
	}
	if m := sixDigitAirDateRe.find(simple); m.ok() {
		mo, d := m.group("airmonth"), m.group("airday")
		if mo != "00" || d != "00" {
			fixed := fmt.Sprintf("20%s.%s.%s", m.group("airyear"), mo, d)
			simple = strings.ReplaceAll(simple, m.group("airdate"), fixed)
		}
	}

	for _, rx := range reportTitleRes {
		matches := rx.findAll(simple)
		if len(matches) == 0 {
			continue
		}
		ok, err := fillEpisode(r, matches, releaseTitle)
		if errors.Is(err, errInvalidDate) {
			return false
		}
		if err != nil || !ok {
			continue
		}
		if r.IsSeasonPack && strings.Contains(strings.ToLower(r.releaseTokens), "special") {
			r.IsSeasonPack = false
			r.Special = true
		}
		first := matches[0]
		r.SubGroup = first.group("subgroup")
		if h := strings.Trim(first.group("hash"), "[]()"); h != "" && h != "1280x720" {
			r.Hash = h
		}
		return true
	}
	return false
}

// parseNumber reads digits in any script ("０７", "٠٧") or a number word.
func parseNumber(v string) (int, error) {
	if n, err := strconv.Atoi(toNumerals(v)); err == nil {
		return n, nil
	}
	if i := slices.Index(numberWords, strings.ToLower(v)); i >= 0 {
		return i, nil
	}
	return 0, fmt.Errorf("%q isn't a number", v)
}

func parseDecimal(v string) (float64, error) {
	return strconv.ParseFloat(toNumerals(v), 64)
}

func toNumerals(s string) string {
	s = norm.NFKC.String(s)
	var b strings.Builder
	for _, c := range s {
		if unicode.IsDigit(c) && (c < '0' || c > '9') {
			b.WriteRune('0' + digitValue(c))
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

// digitValue returns the value of a decimal digit in any script. Unicode
// lays each script's digits out in runs of ten starting at zero, sometimes
// back to back, so count from the start of the whole run, modulo ten.
func digitValue(c rune) rune {
	start := c
	for unicode.IsDigit(start - 1) {
		start--
	}
	return (c - start) % 10
}

func fillEpisode(r *Release, matches []match, releaseTitle string) (bool, error) {
	first := matches[0]
	seriesName := strings.NewReplacer(".", " ", "_", " ").Replace(first.group("title"))
	seriesName = strings.Trim(requestInfoRe.replace(seriesName, ""), " ")

	airYear, _ := strconv.Atoi(first.group("airyear"))
	lastIndex := first.end("title")

	var (
		seasons    []int
		episodes   []int
		absolute   []int
		special    bool
		fullSeason bool
		partial    bool
		airDate    string
		dailyPart  int
	)

	if airYear < 1900 {
		for _, mg := range matches {
			eps := mg.all("episode")
			abs := mg.all("absoluteepisode")
			if len(eps) > 0 {
				a, err := parseNumber(eps[0])
				if err != nil {
					return false, err
				}
				b, err := parseNumber(eps[len(eps)-1])
				if err != nil {
					return false, err
				}
				if a > b {
					return false, nil
				}
				episodes = episodes[:0]
				for e := a; e <= b; e++ {
					episodes = append(episodes, e)
				}
				lastIndex = max(lastIndex, mg.end("episode"))
				if mg.has("special") {
					special = true
				}
			}
			if len(abs) > 0 {
				a, err := parseDecimal(abs[0])
				if err != nil {
					return false, err
				}
				b, err := parseDecimal(abs[len(abs)-1])
				if err != nil {
					return false, err
				}
				if a > b {
					return false, nil
				}
				if a != float64(int(a)) || b != float64(int(b)) {
					if len(abs) != 1 {
						return false, nil
					}
					special = true
					absolute = []int{int(a)}
					lastIndex = max(lastIndex, mg.ends("absoluteepisode")[0])
				} else {
					absolute = absolute[:0]
					for e := int(a); e <= int(b); e++ {
						absolute = append(absolute, e)
					}
					if mg.has("special") {
						special = true
					}
					lastIndex = max(lastIndex, mg.end("absoluteepisode"))
				}
			}
			if len(eps) == 0 && len(abs) == 0 {
				switch {
				case first.group("seasonpart") != "":
					partial = true
				case first.has("special"):
					special = true
				default:
					fullSeason = true
				}
			}
			if len(eps) == 2 && first.has("episodecount") && eps[1] == first.group("episodecount") {
				episodes = nil
				fullSeason = true
			}
		}

		var found []int
		ends := first.ends("season")
		for i, s := range first.all("season") {
			if n, err := strconv.Atoi(s); err == nil {
				found = append(found, n)
				lastIndex = max(lastIndex, ends[i])
			}
		}
		slices.Sort(found)
		found = slices.Compact(found)
		switch {
		case len(found) == 1 || len(found) > 2:
			seasons = found
		case len(found) == 2:
			for s := found[0]; s <= found[1]; s++ {
				seasons = append(seasons, s)
			}
		case len(absolute) == 0 && len(episodes) > 0:
			seasons = []int{1} // mini-series
		default:
			seasons = []int{0}
		}
	} else {
		var month, day int
		switch {
		case first.has("ambiguousairmonth") && first.has("ambiguousairday"):
			month, _ = strconv.Atoi(first.group("ambiguousairmonth"))
			day, _ = strconv.Atoi(first.group("ambiguousairday"))
			if day <= 12 && month <= 12 {
				return false, errInvalidDate
			}
		case first.has("shortairmonth"):
			m, ok := shortMonths[strings.ToLower(first.group("shortairmonth"))]
			if !ok {
				return false, errInvalidDate
			}
			month = m
			day, _ = strconv.Atoi(first.group("airday"))
		default:
			month, _ = strconv.Atoi(first.group("airmonth"))
			day, _ = strconv.Atoi(first.group("airday"))
		}
		if month > 12 {
			month, day = day, month
		}
		date := time.Date(airYear, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		if month < 1 || date.Month() != time.Month(month) || date.Day() != day {
			return false, errInvalidDate
		}
		if date.After(time.Now().AddDate(0, 0, 14)) {
			return false, errInvalidDate
		}
		if airYear < 1970 && first.group("titleyear") == "" {
			return false, errInvalidDate
		}
		lastIndex = max(lastIndex, first.end("airyear"), first.end("airmonth"), first.end("airday"))
		airDate = date.Format("2006-01-02")
		seasons = []int{0}
		if p := first.group("part"); p != "" {
			dailyPart, _ = strconv.Atoi(p)
		}
	}

	rel := []rune(releaseTitle)
	if lastIndex < len(rel) {
		r.releaseTokens = string(rel[lastIndex:])
	} else {
		r.releaseTokens = releaseTitle
	}

	r.Title = seriesName
	r.Season = seasons[0]
	r.Seasons = seasons
	r.IsMultiSeason = len(seasons) > 1
	r.Episodes = episodes
	r.AbsoluteEpisodes = absolute
	r.Special = special
	r.IsSeasonPack = fullSeason
	r.IsPartialSeason = partial
	switch {
	case airDate != "":
		r.Kind = "daily"
		r.AirDate = airDate
		if dailyPart > 0 {
			r.Episodes = []int{dailyPart}
		}
	case fullSeason || partial:
		r.Kind = "season"
	default:
		r.Kind = "episode"
	}
	if ym := seriesYearRe.find(seriesName); ym.ok() {
		r.Year = yearOf(ym.group("year"))
	}
	return true, nil
}
