package decision

import (
	"fmt"
	"slices"
	"strings"

	"github.com/stayarrwhile/stayarrwhile/internal/parser"
)

// The profile's language rule (field notes item 174). A release that names
// no language used to be taken to be in the title's original language, as
// Radarr does, and then judged as if it said so: for Snowpiercer, whose
// TMDB original language is Korean though most of it is spoken in English,
// every untagged release was "Wrong language: Korean" for an English
// profile, and nothing was grabbed. Scene convention runs the other way:
// English releases rarely name their language, others do (GERMAN, FRENCH).
//
// So the rule judges what a release names, and judges a guess as a guess:
//   - It names the wanted language: it passes.
//   - It names no language: it passes when the wanted language is
//     plausible, the original language or one TMDB says the title is spoken
//     in; or English, by scene convention, while TMDB hasn't said what the
//     title is spoken in.
//   - It carries the original audio (a German DL, say): it passes when the
//     wanted language is the original one or one the title is spoken in.
//   - Otherwise it's refused, in words that say what's known and what's a
//     guess.
//
// Custom formats keep Radarr's meaning (ResolveLanguages): a release that
// names no language counts as the original language for a format's
// Language: Original, so TRaSH's formats score as they do in Radarr. Only
// this rule changes.

// checkLanguage is the profile's language rule.
func checkLanguage(s *evalState) string {
	if s.item.IsAlbum() {
		return "" // music releases name no language
	}
	want := wantedLanguage(s.ctx.Profile, s.item)
	if want == "" || want == "unknown" {
		return ""
	}
	if slices.Contains(s.named, want) {
		return ""
	}
	untagged := len(s.named) == 1 && s.named[0] == parser.LangUnknown
	original := slices.Contains(s.named, parser.LangOriginal)
	known := titleLanguages(s.item)
	switch {
	case untagged && plausiblyUntagged(want, s.item, known):
		return ""
	case original && slices.Contains(known, want):
		return ""
	case untagged:
		what := "Names no language"
		if parser.IsMulti(s.cand.Title) {
			what = "Says MULTi but names no language"
		}
		if len(known) == 0 {
			return fmt.Sprintf("%s; profile wants %s", what, LanguageTitle(want))
		}
		return fmt.Sprintf("%s, and %s is in %s; profile wants %s", what, s.item.Title, languageList(known), LanguageTitle(want))
	case original:
		var named []string
		for _, l := range s.named {
			if l != parser.LangOriginal && l != parser.LangUnknown {
				named = append(named, LanguageTitle(l))
			}
		}
		named = append(named, "the original audio")
		if len(known) == 0 {
			return fmt.Sprintf("%s; profile wants %s", strings.Join(named, " and "), LanguageTitle(want))
		}
		return fmt.Sprintf("%s; %s is in %s; profile wants %s", strings.Join(named, " and "), s.item.Title, languageList(known),
			LanguageTitle(want))
	}
	names := make([]string, len(s.named))
	for i, l := range s.named {
		names[i] = LanguageTitle(l)
	}
	return fmt.Sprintf("Wrong language: %s, profile wants %s", strings.Join(names, " + "), LanguageTitle(want))
}

// WantedAudio is what an imported file's audio must include for profile p
// (item 174): nil when any language will do, or when the title's
// languages aren't known. A named language is that language. "Original"
// is the title's own language or one it is spoken in, since its original
// audio may be mostly in another (Snowpiercer's is English); while TMDB
// hasn't said what it is spoken in (a title from before v0.4.4, until its
// next refresh), the original audio can't be told, and nothing is held on
// that guess.
func WantedAudio(p Profile, it Item) []string {
	if it.IsAlbum() {
		return nil
	}
	switch l := strings.ToLower(p.Language); l {
	case "", "any", "unknown":
		return nil
	case "original":
		if it.SpokenLanguages == nil {
			return nil
		}
		return titleLanguages(it)
	default:
		return []string{l}
	}
}

// titleLanguages are the languages a title is known to be in: its original
// language, then the ones TMDB says it is spoken in.
func titleLanguages(it Item) []string {
	var out []string
	if it.OriginalLanguage != "" && it.OriginalLanguage != parser.LangUnknown {
		out = append(out, it.OriginalLanguage)
	}
	for _, l := range it.SpokenLanguages {
		if l != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out
}

// plausiblyUntagged says whether a release that names no language may be
// in want: the title is known to be in it, or it is English and TMDB
// hasn't said what the title is spoken in (scene convention: English
// releases rarely name their language).
func plausiblyUntagged(want string, it Item, known []string) bool {
	if slices.Contains(known, want) {
		return true
	}
	return want == "english" && (it.SpokenLanguages == nil || len(known) == 0)
}

// languageList is "Korean", "Korean and French" or "English, Korean and
// Japanese".
func languageList(langs []string) string {
	names := make([]string, len(langs))
	for i, l := range langs {
		names[i] = LanguageTitle(l)
	}
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}
