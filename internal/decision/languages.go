package decision

import "strings"

// Radarr language IDs, used by custom formats and the compat API.
var languages = []struct {
	ID   int
	Name string
}{
	{0, "unknown"}, {1, "english"}, {2, "french"}, {3, "spanish"}, {4, "german"}, {5, "italian"},
	{6, "danish"}, {7, "dutch"}, {8, "japanese"}, {9, "icelandic"}, {10, "chinese"}, {11, "russian"},
	{12, "polish"}, {13, "vietnamese"}, {14, "swedish"}, {15, "norwegian"}, {16, "finnish"}, {17, "turkish"},
	{18, "portuguese"}, {19, "flemish"}, {20, "greek"}, {21, "korean"}, {22, "hungarian"}, {23, "hebrew"},
	{24, "lithuanian"}, {25, "czech"}, {26, "hindi"}, {27, "romanian"}, {28, "thai"}, {29, "bulgarian"},
	{30, "portuguese (brazil)"}, {31, "arabic"}, {32, "ukrainian"}, {33, "persian"}, {34, "bengali"},
	{35, "slovak"}, {36, "latvian"}, {37, "spanish (latino)"}, {38, "catalan"}, {39, "croatian"},
	{40, "serbian"}, {41, "bosnian"}, {42, "estonian"}, {43, "tamil"}, {44, "indonesian"}, {45, "telugu"},
	{46, "macedonian"}, {47, "slovenian"}, {48, "malayalam"}, {49, "kannada"}, {50, "albanian"},
	{51, "afrikaans"}, {52, "marathi"}, {53, "tagalog"}, {54, "urdu"}, {55, "romansh"}, {56, "mongolian"},
	{57, "georgian"}, {-1, "any"}, {-2, "original"},
}

// languageOriginal is Radarr's "Original" language ID: the title's own.
const languageOriginal = -2

// LanguageName returns the name for a Radarr language ID.
func LanguageName(id int) string {
	for _, l := range languages {
		if l.ID == id {
			return l.Name
		}
	}
	return "unknown"
}

// LanguageID returns the Radarr ID for a language name (0 if unknown).
func LanguageID(name string) int {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, l := range languages {
		if l.Name == name {
			return l.ID
		}
	}
	return 0
}

// LanguageTitle is the display form: "Portuguese (Brazil)".
func LanguageTitle(name string) string {
	if name == "" {
		return ""
	}
	parts := strings.Fields(name)
	for i, p := range parts {
		if strings.HasPrefix(p, "(") && len(p) > 1 {
			parts[i] = "(" + strings.ToUpper(p[1:2]) + p[2:]
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + p[1:]
	}
	return strings.Join(parts, " ")
}

// Languages lists every (id, name) pair for selects and the compat API.
func Languages() []struct {
	ID   int
	Name string
} {
	return languages
}

// ISO 639-1 codes TMDB uses for original_language.
var isoToName = map[string]string{
	"en": "english", "fr": "french", "es": "spanish", "de": "german", "it": "italian", "da": "danish",
	"nl": "dutch", "ja": "japanese", "is": "icelandic", "zh": "chinese", "cn": "chinese", "ru": "russian",
	"pl": "polish", "vi": "vietnamese", "sv": "swedish", "no": "norwegian", "nb": "norwegian", "fi": "finnish",
	"tr": "turkish", "pt": "portuguese", "el": "greek", "ko": "korean", "hu": "hungarian", "he": "hebrew",
	"lt": "lithuanian", "cs": "czech", "hi": "hindi", "ro": "romanian", "th": "thai", "bg": "bulgarian",
	"ar": "arabic", "uk": "ukrainian", "fa": "persian", "bn": "bengali", "sk": "slovak", "lv": "latvian",
	"ca": "catalan", "hr": "croatian", "sr": "serbian", "bs": "bosnian", "et": "estonian", "ta": "tamil",
	"id": "indonesian", "te": "telugu", "mk": "macedonian", "sl": "slovenian", "ml": "malayalam",
	"kn": "kannada", "sq": "albanian", "af": "afrikaans", "mr": "marathi", "tl": "tagalog", "ur": "urdu",
	"mn": "mongolian", "ka": "georgian", "cy": "welsh",
}

// LanguageFromISO maps an ISO 639-1 code to a language name.
func LanguageFromISO(code string) string {
	if n, ok := isoToName[strings.ToLower(code)]; ok {
		return n
	}
	return "unknown"
}
