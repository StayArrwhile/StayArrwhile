package mediainfo

import "strings"

// lang is one language StayArrwhile knows (subtitles, audio tracks): its ISO 639-1
// code (what sidecars and OpenSubtitles use), its ISO 639-2 codes (what
// ffprobe reports for embedded tracks, bibliographic and terminology forms)
// and its English name.
type lang struct {
	Code  string
	Three []string
	Name  string
}

var langs = []lang{
	{"en", []string{"eng"}, "English"}, {"cy", []string{"wel", "cym"}, "Welsh"}, {"ga", []string{"gle"}, "Irish"},
	{"gd", []string{"gla"}, "Scottish Gaelic"}, {"fr", []string{"fre", "fra"}, "French"}, {"de", []string{"ger", "deu"}, "German"},
	{"es", []string{"spa"}, "Spanish"}, {"it", []string{"ita"}, "Italian"}, {"pt", []string{"por"}, "Portuguese"},
	{"pt-BR", []string{"pob"}, "Portuguese (Brazil)"}, {"nl", []string{"dut", "nld"}, "Dutch"}, {"sv", []string{"swe"}, "Swedish"},
	{"da", []string{"dan"}, "Danish"}, {"no", []string{"nor", "nob", "nno"}, "Norwegian"}, {"fi", []string{"fin"}, "Finnish"},
	{"is", []string{"ice", "isl"}, "Icelandic"}, {"pl", []string{"pol"}, "Polish"}, {"cs", []string{"cze", "ces"}, "Czech"},
	{"sk", []string{"slo", "slk"}, "Slovak"}, {"sl", []string{"slv"}, "Slovenian"}, {"hr", []string{"hrv"}, "Croatian"},
	{"sr", []string{"srp"}, "Serbian"}, {"bs", []string{"bos"}, "Bosnian"}, {"hu", []string{"hun"}, "Hungarian"},
	{"ro", []string{"rum", "ron"}, "Romanian"}, {"bg", []string{"bul"}, "Bulgarian"}, {"el", []string{"gre", "ell"}, "Greek"},
	{"tr", []string{"tur"}, "Turkish"}, {"ru", []string{"rus"}, "Russian"}, {"uk", []string{"ukr"}, "Ukrainian"},
	{"lt", []string{"lit"}, "Lithuanian"}, {"lv", []string{"lav"}, "Latvian"}, {"et", []string{"est"}, "Estonian"},
	{"he", []string{"heb"}, "Hebrew"}, {"ar", []string{"ara"}, "Arabic"}, {"fa", []string{"per", "fas"}, "Persian"},
	{"hi", []string{"hin"}, "Hindi"}, {"bn", []string{"ben"}, "Bengali"}, {"ta", []string{"tam"}, "Tamil"},
	{"te", []string{"tel"}, "Telugu"}, {"th", []string{"tha"}, "Thai"}, {"vi", []string{"vie"}, "Vietnamese"},
	{"id", []string{"ind"}, "Indonesian"}, {"ms", []string{"may", "msa"}, "Malay"}, {"tl", []string{"tgl", "fil"}, "Tagalog"},
	{"zh", []string{"chi", "zho"}, "Chinese"}, {"zh-TW", []string{"zht"}, "Chinese (traditional)"}, {"ja", []string{"jpn"}, "Japanese"},
	{"ko", []string{"kor"}, "Korean"}, {"ca", []string{"cat"}, "Catalan"}, {"eu", []string{"baq", "eus"}, "Basque"},
	{"gl", []string{"glg"}, "Galician"}, {"sq", []string{"alb", "sqi"}, "Albanian"}, {"mk", []string{"mac", "mkd"}, "Macedonian"},
	{"af", []string{"afr"}, "Afrikaans"}, {"ka", []string{"geo", "kat"}, "Georgian"}, {"ur", []string{"urd"}, "Urdu"},
}

// Languages lists the codes and names, for the profile editor.
func Languages() []struct{ Code, Name string } {
	out := make([]struct{ Code, Name string }, 0, len(langs))
	for _, l := range langs {
		out = append(out, struct{ Code, Name string }{l.Code, l.Name})
	}
	return out
}

// Normalize turns an ISO 639-1 or 639-2 code (any case), or an English
// language name, into the ISO 639-1 code StayArrwhile uses. "" if unknown.
func Normalize(code string) string {
	c := strings.TrimSpace(code)
	if c == "" {
		return ""
	}
	low := strings.ToLower(strings.ReplaceAll(c, "_", "-"))
	for _, l := range langs {
		if strings.ToLower(l.Code) == low || strings.EqualFold(l.Name, c) {
			return l.Code
		}
		for _, t := range l.Three {
			if t == low {
				return l.Code
			}
		}
	}
	// "pt-PT", "en-GB", "es-419": the base language.
	if i := strings.IndexByte(low, '-'); i == 2 {
		return Normalize(low[:2])
	}
	return ""
}

// LanguageName is the English name for a code ("en" → "English").
func LanguageName(code string) string {
	n := Normalize(code)
	for _, l := range langs {
		if l.Code == n {
			return l.Name
		}
	}
	return code
}
