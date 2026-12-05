package parser

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	// Words dropped when comparing titles.
	cleanTitleWordsRe = mustRe(`(?:^|[^a-z0-9])(?:a|an|the|and|or|of)(?=$|[^a-z0-9])`)
	cleanTitleRe      = mustRe(`[^\p{L}\p{N}]+`)
)

// CleanTitle reduces a title to a comparable key: lower case, accents
// transliterated, "&" read as "and", articles and punctuation removed.
// "The Man from U.N.C.L.E." and "man.from.uncle" give the same key.
func CleanTitle(title string) string {
	s := strings.ToLower(Transliterate(title))
	s = strings.ReplaceAll(s, "&", " and ")
	s = strings.ReplaceAll(s, "'", "")
	s = strings.ReplaceAll(s, "’", "")
	s = cleanTitleWordsRe.replace(" "+s+" ", " ")
	s = cleanTitleRe.replace(s, "")
	if s == "" {
		// A title made only of stop words ("The", "A") keeps its letters.
		return cleanTitleRe.replace(strings.ToLower(Transliterate(title)), "")
	}
	return s
}

// special letters NFD doesn't decompose.
var translit = map[rune]string{
	'ß': "ss", 'æ': "ae", 'Æ': "AE", 'ø': "o", 'Ø': "O", 'œ': "oe", 'Œ': "OE", 'ł': "l", 'Ł': "L",
	'đ': "d", 'Đ': "D", 'ð': "d", 'þ': "th", 'Þ': "TH", 'ı': "i",
}

// Transliterate strips diacritics: "Amélie" → "Amelie".
func Transliterate(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if t, ok := translit[r]; ok {
			b.WriteString(t)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// NormalizeSpaces collapses runs of spaces and trims.
func NormalizeSpaces(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
