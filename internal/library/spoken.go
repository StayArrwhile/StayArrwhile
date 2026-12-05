package library

import (
	"encoding/json"
	"slices"

	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/metadata/tmdb"
)

// Spoken languages (field notes item 174): the languages a title is spoken
// in, from TMDB, kept beside its original language. A release that names
// no language is judged by them: Snowpiercer's original language is
// Korean, but most of it is spoken in English.

// spokenJSON is what spoken_languages_json holds for TMDB's list: language
// names, as original_language holds one, or an empty string when the answer
// had no list (not fetched, which isn't "none spoken").
func spokenJSON(langs []tmdb.SpokenLanguage) string {
	if langs == nil {
		return ""
	}
	names := []string{}
	for _, l := range langs {
		if n := decision.LanguageFromISO(l.ISO); n != "unknown" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	b, _ := json.Marshal(names)
	return string(b)
}

// SpokenLanguages reads spoken_languages_json: nil when it isn't known yet
// (a title from the Radarr or Sonarr import before its first refresh).
func SpokenLanguages(js string) []string {
	if js == "" {
		return nil
	}
	names := []string{}
	if err := json.Unmarshal([]byte(js), &names); err != nil {
		return nil
	}
	return names
}
