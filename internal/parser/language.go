package parser

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Language names are lowercase English words ("english", "german"). The
// special value "unknown" means the title named no language; the decision
// engine then assumes the item's original language, as it does for
// "original" (a German DL release, say).
const (
	LangUnknown  = "unknown"
	LangOriginal = "original"
)

// Ported from Radarr's and Sonarr's LanguageParser.cs (GPL-3.0). The two
// have drifted apart, so films use Radarr's rules and episodes Sonarr's.
type languageRules struct {
	words []langWords
	// caseSensitive and groups map named groups to languages (the group
	// name is the language, except "brazilian").
	caseSensitive, groups re
	firstCaseSensitive    bool          // Sonarr reads only the first case-sensitive match
	clean                 *substitution // applied first, if set
}

type langWords struct {
	lang  string
	words []string
}

var (
	filmLanguages = languageRules{
		words: []langWords{
			{"english", []string{"english"}}, {"spanish", []string{"spanish"}}, {"danish", []string{"danish"}},
			{"dutch", []string{"dutch"}}, {"japanese", []string{"japanese"}}, {"icelandic", []string{"icelandic"}},
			{"chinese", []string{"mandarin", "cantonese", "chinese"}}, {"korean", []string{"korean"}},
			{"russian", []string{"russian"}}, {"romanian", []string{"romanian"}}, {"hindi", []string{"hindi"}},
			{"arabic", []string{"arabic"}}, {"thai", []string{"thai"}}, {"bulgarian", []string{"bulgarian"}},
			{"polish", []string{"polish"}}, {"vietnamese", []string{"vietnamese"}}, {"swedish", []string{"swedish"}},
			{"norwegian", []string{"norwegian"}}, {"finnish", []string{"finnish"}}, {"turkish", []string{"turkish"}},
			{"portuguese", []string{"portuguese"}}, {"portuguese (brazil)", []string{"brazilian"}},
			{"hungarian", []string{"hungarian"}}, {"hebrew", []string{"hebrew"}}, {"ukrainian", []string{"ukrainian"}},
			{"persian", []string{"persian"}}, {"bengali", []string{"bengali"}}, {"slovak", []string{"slovak"}},
			{"latvian", []string{"latvian"}}, {"spanish (latino)", []string{"latino"}}, {"tamil", []string{"tamil"}},
			{"telugu", []string{"telugu"}}, {"malayalam", []string{"malayalam"}}, {"kannada", []string{"kannada"}},
			{"albanian", []string{"albanian"}}, {"afrikaans", []string{"afrikaans"}}, {"marathi", []string{"marathi"}},
			{"tagalog", []string{"tagalog"}},
		},
		caseSensitive: mustRe(`(?:(?i)(?<!SUB[\W|_|^]))(?:(?<english>\bEN\b)|(?<lithuanian>\bLT\b)|(?<czech>\bCZ\b)|(?<polish>\bPL\b)|(?<bulgarian>\bBG\b)|(?<slovak>\bSK\b)|(?<german>\bDE\b)|(?<spanish>\b(?<!DTS[._ -])ES\b))(?:(?i)(?![\W|_|^]SUB))`, true),
		groups:        mustRe(`(?:\W|_|^)(?<english>\beng\b)|(?<italian>\b(?:ita|italian)\b)|(?<german>(?:swiss)?german\b|videomann|ger[. ]dub|\bger\b)|(?<flemish>flemish)|(?<bulgarian>bgaudio)|(?<romanian>rodubbed)|(?<brazilian>\b(dublado|pt-BR)\b)|(?<greek>greek)|(?<french>\b(?:FR|VO|VF|VFF|VFQ|VFI|VF2|TRUEFRENCH|FRENCH|FRE|FRA)\b)|(?<russian>\b(?:rus|ru)\b)|(?<hungarian>\b(?:HUNDUB|HUN)\b)|(?<hebrew>\b(?:HebDub|HebDubbed)\b)|(?<polish>\b(?:PL\W?DUB|DUB\W?PL|LEK\W?PL|PL\W?LEK)\b)|(?<chinese>\[(?:CH[ST]|BIG5|GB)\]|简|繁|字幕)|(?<ukrainian>(?:(?:\dx)?UKR))|(?<spanish>\b(?:español|castellano)\b)|(?<catalan>\b(?:catalan?|catalán|català)\b)|(?<latvian>\b(?:lat|lav|lv)\b)|(?<telugu>\btel\b)|(?<vietnamese>\bVIE\b)|(?<japanese>\bJAP\b)|(?<korean>\bKOR\b)|(?<urdu>\burdu\b)|(?<romansh>\b(?:romansh|rumantsch|romansch)\b)|(?<mongolian>\b(?:mongolian|khalkha)\b)|(?<georgian>\b(?:georgian|geo|ka|kat)\b)|(?<irish>\b(?:irish|gaeilge)\b)|(?<original>\b(?:orig|original)\b)`),
	}

	episodeLanguagesOnly = `(?<english>\b(?:ing|eng)\b)|(?<italian>\b(?:ita|italian)\b)|(?<german>(?:swiss)?german\b|videomann|ger[. ]dub|\bger\b)|(?<flemish>flemish)|(?<greek>greek)|(?<french>(?:_|\b)(?:FR|VF|VF2|VFF|VFI|VFQ|TRUEFRENCH|FRENCH|FRE|FRA)(?:_|\b))|(?<russian>\b(?:rus|ru)\b)|(?<hungarian>\b(?:HUNDUB|HUN)\b)|(?<hebrew>\bHebDub\b)|(?<polish>\b(?:PL\W?DUB|DUB\W?PL|LEK\W?PL|PL\W?LEK)\b)|(?<chinese>\[(?:CH[ST]|BIG5|GB)\]|简|繁|字幕|国语音轨[.+])|(?<bulgarian>\bbgaudio\b)|(?<spanish>\b(?:español|castellano|esp|spa(?!\(Latino\)))\b)|(?<ukrainian>\b(?:\dx?)?(?:ukr))|(?<thai>\b(?:THAI)\b)|(?<romanian>\b(?:RoDubbed|ROMANIAN)\b)|(?<catalan>[-,. ]cat[. ](?:DD|subs)|\b(?:catalan|catalán)\b)|(?<latvian>\b(?:lat|lav|lv)\b)|(?<turkish>\b(?:tur)\b)|(?<urdu>\burdu\b)|(?<romansh>\b(?:romansh|rumantsch|romansch)\b)|(?<georgian>\b(?:geo|ka|kat|georgian)\b)|(?<irish>\b(?:irish|gaeilge)\b)|(?<japanese>\(JA\)|JAP|JPN)|(?<portuguese>[_. ]por[_. ])|(?<original>\b(?:orig|original)\b)`

	episodeLanguages = languageRules{
		words: []langWords{
			{"spanish", []string{"spanish"}}, {"danish", []string{"danish"}}, {"dutch", []string{"dutch"}},
			{"japanese", []string{"japanese"}}, {"icelandic", []string{"icelandic"}},
			{"chinese", []string{"mandarin", "cantonese", "chinese"}}, {"korean", []string{"korean"}},
			{"russian", []string{"russian"}}, {"polish", []string{"polish"}}, {"vietnamese", []string{"vietnamese"}},
			{"swedish", []string{"swedish"}}, {"norwegian", []string{"norwegian"}}, {"finnish", []string{"finnish"}},
			{"turkish", []string{"turkish"}}, {"portuguese", []string{"portuguese"}}, {"hungarian", []string{"hungarian"}},
			{"hebrew", []string{"hebrew"}}, {"arabic", []string{"arabic"}}, {"hindi", []string{"hindi"}},
			{"malayalam", []string{"malayalam"}}, {"ukrainian", []string{"ukrainian"}}, {"bulgarian", []string{"bulgarian"}},
			{"slovak", []string{"slovak"}}, {"portuguese (brazil)", []string{"brazilian", "dublado"}},
			{"spanish (latino)", []string{"latino"}}, {"latvian", []string{"latvian"}},
			{"azerbaijani", []string{"azerbaijani", "azerbaijan"}}, {"uzbek", []string{"uzbek", "uzbekistan"}},
			{"english", []string{"english"}},
		},
		caseSensitive:      mustRe(`(?:(?i)(?<!SUB[\W|_|^]))(?:(?<lithuanian>\bLT\b)|(?<czech>\bCZ\b)|(?<polish>\bPL\b)|(?<bulgarian>\bBG\b)|(?<slovak>\bSK\b)|(?<german>\bDE\b))(?:(?i)(?![\W|_|^]SUB))`, true),
		firstCaseSensitive: true,
		// Languages followed by "subs" are subtitle languages, not audio.
		groups: mustRe(`(?:` + episodeLanguagesOnly + `)(?!(?:[-_. ](?:` + episodeLanguagesOnly + `))*[-_. ]subs?)`),
		clean:  &substitution{mustRe(`.*?[_. ](S\d{2}(?:E\d{2,4})*[_. ].*)`), "$1"},
	}

	extraLanguageWords = map[string]string{
		"french": "french", "czech": "czech", "catalan": "catalan", "estonian": "estonian",
		"lithuanian": "lithuanian", "persian": "persian", "farsi": "persian", "bengali": "bengali",
		"tamil": "tamil", "telugu": "telugu", "kannada": "kannada", "albanian": "albanian",
		"afrikaans": "afrikaans", "marathi": "marathi", "tagalog": "tagalog", "urdu": "urdu",
		"romansh": "romansh", "mongolian": "mongolian", "georgian": "georgian", "slovenian": "slovenian",
		"croatian": "croatian", "serbian": "serbian", "macedonian": "macedonian", "bosnian": "bosnian",
		"indonesian": "indonesian", "malay": "malay", "welsh": "welsh", "romanian": "romanian",
		"thai": "thai", "arabic": "arabic", "italian": "italian", "german": "german", "greek": "greek",
	}
	extraLanguageWordsRe = mustRe(`(?<![a-z])(?:` + strings.Join(slices.Sorted(maps.Keys(extraLanguageWords)), "|") + `)(?![a-z])`)
	nordicRe             = mustRe(`\bNORDiC\b`)
	multiWordRe          = mustRe(`[_. ](?<multi>multi)[_. ]`) // Radarr's MultiRegex

	germanDualLanguageRe  = mustRe(`(?<!WEB[-_. ]?)\bDL\b`)
	germanMultiLanguageRe = mustRe(`\bML\b`)

	subtitleLanguageRe = mustRe(`.+?[-_. ](?<iso_code>[a-z]{2,3})([-_. ](?<tags>full|forced|foreign|default|cc|psdh|sdh))*$`)
	multiRe            = mustRe(`(?<!(WEB-DL|\[)[-_. ]?)\b(?:MULTi|DUAL|DL)\b(?![-_. ]?(?:\]|SUBS))`)
)

// ParseLanguages returns the languages a film title names (Radarr's rules),
// or ["unknown"].
func ParseLanguages(title string) []string { return parseLanguages(title, filmLanguages) }

// ParseEpisodeLanguages does the same for an episode name (Sonarr's rules);
// pass the part after the episode numbering.
func ParseEpisodeLanguages(title string) []string { return parseLanguages(title, episodeLanguages) }

func parseLanguages(title string, rules languageRules) []string {
	if rules.clean != nil {
		title, _ = rules.clean.apply(title)
	}
	lower := strings.ToLower(title)
	var langs []string
	add := func(l string) {
		if !slices.Contains(langs, l) {
			langs = append(langs, l)
		}
	}
	for _, w := range rules.words {
		for _, word := range w.words {
			if strings.Contains(lower, word) {
				add(w.lang)
				break
			}
		}
	}
	groupLang := func(m match) {
		for _, g := range m.m.Groups() {
			name := g.Name
			if name == "" || (name[0] >= '0' && name[0] <= '9') || len(g.Captures) == 0 {
				continue
			}
			if name == "brazilian" {
				add("portuguese (brazil)")
			} else {
				add(name)
			}
		}
	}
	if rules.firstCaseSensitive {
		if m := rules.caseSensitive.find(title); m.ok() {
			groupLang(m)
		}
	} else {
		for _, m := range rules.caseSensitive.findAll(title) {
			groupLang(m)
		}
	}
	for _, m := range rules.groups.findAll(title) {
		groupLang(m)
	}
	// StayArrwhile additions, beyond upstream: whole language words that
	// upstream's lists miss, NORDiC, and MULTi implying English.
	for _, m := range extraLanguageWordsRe.findAll(title) {
		add(extraLanguageWords[strings.ToLower(m.String())])
	}
	if nordicRe.is(title) {
		for _, l := range []string{"danish", "finnish", "norwegian", "swedish"} {
			add(l)
		}
	}
	if len(langs) > 0 && multiWordRe.is(title) && !slices.Contains(langs, LangOriginal) {
		add("english")
	}
	if len(langs) == 0 {
		return []string{LangUnknown}
	}
	if len(langs) == 1 && langs[0] == "german" {
		switch {
		case germanDualLanguageRe.is(title):
			add(LangOriginal)
		case germanMultiLanguageRe.is(title):
			add(LangOriginal)
			add("english")
		}
	}
	slices.Sort(langs)
	return langs
}

// IsMulti reports whether a title says it carries several audio languages.
func IsMulti(title string) bool { return multiRe.is(title) }

// SubtitleLanguage returns the ISO code and tags of a subtitle file name
// such as "Film.2024.en.forced.srt" (phase 7 uses it fully).
func SubtitleLanguage(name string) (code string, tags []string) {
	base := strings.TrimSuffix(name, pathExt(name))
	m := subtitleLanguageRe.find(base)
	if !m.ok() {
		return "", nil
	}
	return strings.ToLower(m.group("iso_code")), m.all("tags")
}

func pathExt(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 && i > strings.LastIndexAny(name, `/\`) {
		return name[i:]
	}
	return ""
}

// maskTitle replaces the parsed title inside a release name with a neutral
// placeholder before language detection, so "German Bight" or "The
// Italian Job" don't count as language tags (Radarr does the same).
func maskTitle(release, title string) string {
	words := strings.FieldsFunc(title, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(words) == 0 {
		return release
	}
	for i, w := range words {
		words[i] = regexp.QuoteMeta(w)
	}
	re, err := regexp.Compile(`(?i)` + strings.Join(words, `[\W_]+`))
	if err != nil {
		return release
	}
	loc := re.FindStringIndex(release)
	if loc == nil {
		return release
	}
	return release[:loc[0]] + "A.Movie" + release[loc[1]:]
}
