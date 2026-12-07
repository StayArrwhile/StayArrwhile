package parser

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// Case is one corpus line. Only the fields present in Expected are checked.
type Case struct {
	Title    string   `json:"title"`
	Kind     string   `json:"kind"` // film | tv | any
	Expected Expected `json:"expected"`
	Src      string   `json:"src,omitempty"`
	// Fn, when set, checks one part of the parser on its own, as the
	// upstream test did: "languages" runs only the language parser;
	// "seriesName" falls back to the whole name when nothing parses
	// (Sonarr's ParseSeriesName).
	Fn string `json:"fn,omitempty"`
}

// Expected holds the checked fields; nil means "not checked".
type Expected struct {
	Title            *string `json:"title,omitempty"`
	Year             *int    `json:"year,omitempty"`
	Edition          *string `json:"edition,omitempty"`
	Season           *int    `json:"season,omitempty"`
	Seasons          *[]int  `json:"seasons,omitempty"`
	Episodes         *[]int  `json:"episodes,omitempty"`
	AbsoluteEpisodes *[]int  `json:"absoluteEpisodes,omitempty"`
	AirDate          *string `json:"airDate,omitempty"`
	FullSeason       *bool   `json:"fullSeason,omitempty"`
	MultiSeason      *bool   `json:"multiSeason,omitempty"`
	Special          *bool   `json:"special,omitempty"`
	Quality          *string `json:"quality,omitempty"`
	// SourceGuessed: the name gave no source, only a resolution.
	SourceGuessed    *bool     `json:"sourceGuessed,omitempty"`
	Version          *int      `json:"version,omitempty"`
	Real             *int      `json:"real,omitempty"`
	Repack           *bool     `json:"repack,omitempty"`
	Languages        *[]string `json:"languages,omitempty"`
	LanguagesInclude *[]string `json:"languagesInclude,omitempty"` // each must be present
	ReleaseGroup     *string   `json:"releaseGroup,omitempty"`
	Hash             *string   `json:"hash,omitempty"`
	Parsed           *bool     `json:"parsed,omitempty"` // false: must not parse
	// Upscaled and Interpolated: the name says the picture was blown up from
	// a lower resolution, or frames were made up to raise the frame rate.
	Upscaled     *bool `json:"upscaled,omitempty"`
	Interpolated *bool `json:"interpolated,omitempty"`
	// Music (phase 8; kind "music").
	Artist      *string `json:"artist,omitempty"`
	Album       *string `json:"album,omitempty"`
	Discography *bool   `json:"discography,omitempty"`
	BitDepth    *int    `json:"bitDepth,omitempty"`
	SampleRate  *int    `json:"sampleRate,omitempty"`
	AudioSource *string `json:"audioSource,omitempty"`
}

func loadCorpus(t testing.TB) map[string][]Case {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "parser", "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]Case{}
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		line := 0
		for sc.Scan() {
			line++
			text := strings.TrimSpace(sc.Text())
			if text == "" || strings.HasPrefix(text, "//") {
				continue
			}
			var c Case
			dec := json.NewDecoder(strings.NewReader(text))
			dec.DisallowUnknownFields()
			if err := dec.Decode(&c); err != nil {
				t.Fatalf("%s:%d: %v", f, line, err)
			}
			out[filepath.Base(f)] = append(out[filepath.Base(f)], c)
		}
		_ = fh.Close()
		if err := sc.Err(); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func parseFor(c Case) (Release, bool) {
	if c.Fn == "languages" {
		if c.Kind == "tv" {
			return Release{Languages: ParseEpisodeLanguages(c.Title)}, true
		}
		return Release{Languages: ParseLanguages(c.Title)}, true
	}
	if c.Fn == "seriesName" {
		r, ok := parse(c.Title, true, false)
		if !ok {
			r.Title = c.Title
		}
		return r, true
	}
	switch c.Kind {
	case "music":
		r := ParseMusic(c.Title)
		return r, r.Kind == "album" || r.Kind == "discography"
	case "film":
		return parse(c.Title, false, true)
	case "tv":
		return parse(c.Title, true, false)
	}
	return parse(c.Title, true, true)
}

// check returns the differences between a parse and the expectation.
func check(c Case, r Release, ok bool) []string {
	var diffs []string
	e := c.Expected
	add := func(field string, want, got any) {
		diffs = append(diffs, fmt.Sprintf("%s: want %v, got %v", field, want, got))
	}
	if e.Parsed != nil {
		if *e.Parsed != ok {
			add("parsed", *e.Parsed, ok)
		}
		if !*e.Parsed {
			return diffs
		}
	}
	needsMatch := e.Title != nil || e.Year != nil || e.Season != nil || e.Episodes != nil ||
		e.AbsoluteEpisodes != nil || e.AirDate != nil || e.FullSeason != nil
	if needsMatch && !ok {
		return []string{"did not parse"}
	}
	clean := CleanTitle
	if c.Fn == "seriesName" {
		clean = sonarrCleanSeriesTitle
	}
	if e.Title != nil && clean(*e.Title) != clean(r.Title) {
		add("title", *e.Title, r.Title)
	}
	if e.Year != nil && *e.Year != r.Year {
		add("year", *e.Year, r.Year)
	}
	if e.Edition != nil && !strings.EqualFold(*e.Edition, r.Edition) {
		add("edition", *e.Edition, r.Edition)
	}
	if e.Season != nil && *e.Season != r.Season {
		add("season", *e.Season, r.Season)
	}
	if e.Seasons != nil && !slices.Equal(*e.Seasons, r.Seasons) {
		add("seasons", *e.Seasons, r.Seasons)
	}
	if e.Episodes != nil && !slices.Equal(*e.Episodes, nilIfEmpty(r.Episodes)) && (len(*e.Episodes) != 0 || len(r.Episodes) != 0) {
		add("episodes", *e.Episodes, r.Episodes)
	}
	if e.AbsoluteEpisodes != nil && !slices.Equal(*e.AbsoluteEpisodes, r.AbsoluteEpisodes) && (len(*e.AbsoluteEpisodes) != 0 || len(r.AbsoluteEpisodes) != 0) {
		add("absoluteEpisodes", *e.AbsoluteEpisodes, r.AbsoluteEpisodes)
	}
	if e.AirDate != nil && *e.AirDate != r.AirDate {
		add("airDate", *e.AirDate, r.AirDate)
	}
	if e.FullSeason != nil && *e.FullSeason != r.IsSeasonPack {
		add("fullSeason", *e.FullSeason, r.IsSeasonPack)
	}
	if e.MultiSeason != nil && *e.MultiSeason != r.IsMultiSeason {
		add("multiSeason", *e.MultiSeason, r.IsMultiSeason)
	}
	if e.Special != nil && *e.Special != r.Special {
		add("special", *e.Special, r.Special)
	}
	if e.Quality != nil && !strings.EqualFold(*e.Quality, r.Quality.Quality.Name) {
		add("quality", *e.Quality, r.Quality.Quality.Name)
	}
	if e.SourceGuessed != nil && *e.SourceGuessed != r.Quality.SourceGuessed {
		add("sourceGuessed", *e.SourceGuessed, r.Quality.SourceGuessed)
	}
	if e.Version != nil && *e.Version != r.Quality.Revision.Version {
		add("version", *e.Version, r.Quality.Revision.Version)
	}
	if e.Real != nil && *e.Real != r.Quality.Revision.Real {
		add("real", *e.Real, r.Quality.Revision.Real)
	}
	if e.Repack != nil && *e.Repack != r.Quality.Revision.IsRepack {
		add("repack", *e.Repack, r.Quality.Revision.IsRepack)
	}
	if e.Languages != nil {
		want := slices.Clone(*e.Languages)
		sort.Strings(want)
		if !slices.Equal(want, r.Languages) {
			add("languages", want, r.Languages)
		}
	}
	if e.LanguagesInclude != nil {
		for _, l := range *e.LanguagesInclude {
			if !slices.Contains(r.Languages, l) {
				add("languages", "including "+l, r.Languages)
			}
		}
	}
	if e.ReleaseGroup != nil && *e.ReleaseGroup != r.ReleaseGroup {
		add("releaseGroup", *e.ReleaseGroup, r.ReleaseGroup)
	}
	if e.Hash != nil && !strings.EqualFold(strings.Trim(*e.Hash, "[]"), strings.Trim(r.Hash, "[]")) {
		add("hash", *e.Hash, r.Hash)
	}
	if e.Upscaled != nil && *e.Upscaled != r.Flags.Upscaled {
		add("upscaled", *e.Upscaled, r.Flags.Upscaled)
	}
	if e.Interpolated != nil && *e.Interpolated != r.Flags.Interpolated {
		add("interpolated", *e.Interpolated, r.Flags.Interpolated)
	}
	if e.Artist != nil && CleanTitle(*e.Artist) != CleanTitle(r.Artist) {
		add("artist", *e.Artist, r.Artist)
	}
	if e.Album != nil && CleanTitle(*e.Album) != CleanTitle(r.Album) {
		add("album", *e.Album, r.Album)
	}
	if e.Discography != nil && *e.Discography != r.IsDiscography {
		add("discography", *e.Discography, r.IsDiscography)
	}
	if e.BitDepth != nil && *e.BitDepth != r.BitDepth {
		add("bitDepth", *e.BitDepth, r.BitDepth)
	}
	if e.SampleRate != nil && *e.SampleRate != r.SampleRate {
		add("sampleRate", *e.SampleRate, r.SampleRate)
	}
	if e.AudioSource != nil && *e.AudioSource != r.AudioSource {
		add("audioSource", *e.AudioSource, r.AudioSource)
	}
	return diffs
}

func nilIfEmpty(s []int) []int {
	if len(s) == 0 {
		return nil
	}
	return s
}

// MinCorpus is the phase 2 floor. The corpus only grows.
const MinCorpus = 3000

func TestCorpus(t *testing.T) {
	corpus := loadCorpus(t)
	total, failed := 0, 0
	for file, cases := range corpus {
		for i, c := range cases {
			total++
			r, ok := parseFor(c)
			if d := check(c, r, ok); len(d) > 0 {
				failed++
				if failed <= 400 {
					t.Errorf("%s #%d %q:\n    %s", file, i+1, c.Title, strings.Join(d, "\n    "))
				}
			}
		}
	}
	t.Logf("parser corpus: %d cases, %d failed", total, failed)
	if failed > 400 {
		t.Errorf("…and %d more failures", failed-400)
	}
	if os.Getenv("PARSER_CORPUS_PARTIAL") == "" && total < MinCorpus {
		t.Errorf("corpus has %d cases; phase 2 needs at least %d", total, MinCorpus)
	}
}

// sonarrSeriesNormalizeRe is Sonarr's NormalizeRegex: articles and joining
// words go unless they start the title, then everything not a letter or digit.
var sonarrSeriesNormalizeRe = mustRe(`((?:\b|_)(?<!^)([aà](?!$)|an|the|and|or|of)(?!$)(?:\b|_))|\W|_`)

// sonarrCleanSeriesTitle is Sonarr's CleanSeriesTitle, which its
// ParseSeriesName tests compare with.
func sonarrCleanSeriesTitle(t string) string {
	if _, err := strconv.ParseInt(t, 10, 64); err == nil {
		return t
	}
	return strings.ToLower(Transliterate(sonarrSeriesNormalizeRe.replace(t, "")))
}
