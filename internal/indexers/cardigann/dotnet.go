package cardigann

import (
	"regexp"
	"strings"
)

// .NET regexes name Unicode blocks (\p{IsCJKUnifiedIdeographs}); regexp2
// knows categories and scripts but not blocks, so the blocks definitions
// use are rewritten as code-point ranges.
var dotnetBlocks = map[string]string{
	"BasicLatin":                     `\u0000-\u007F`,
	"Latin-1Supplement":              `\u0080-ÿ`,
	"LatinExtended-A":                `Ā-ſ`,
	"LatinExtended-B":                `ƀ-ɏ`,
	"GreekandCoptic":                 `Ͱ-Ͽ`,
	"Greek":                          `Ͱ-Ͽ`,
	"Cyrillic":                       `Ѐ-ӿ`,
	"Hebrew":                         `֐-׿`,
	"Arabic":                         `؀-ۿ`,
	"Thai":                           `฀-๿`,
	"Hiragana":                       `぀-ゟ`,
	"Katakana":                       `゠-ヿ`,
	"CJKSymbolsandPunctuation":       `　-〿`,
	"CJKUnifiedIdeographsExtensionA": `㐀-䶿`,
	"CJKUnifiedIdeographs":           `一-鿿`,
	"HangulSyllables":                `가-힯`,
	"CJKCompatibilityIdeographs":     `豈-﫿`,
	"HalfwidthandFullwidthForms":     `＀-￯`,
}

var blockRe = regexp.MustCompile(`\\p\{Is([A-Za-z0-9-]+)\}`)

// dotnetPattern rewrites \p{IsBlock} as a range ("[...]" outside a class).
func dotnetPattern(p string) string {
	if !strings.Contains(p, `\p{Is`) {
		return p
	}
	var b strings.Builder
	inClass := false
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c == '\\' && i+1 < len(p) {
			if m := blockRe.FindStringSubmatch(p[i:]); m != nil && strings.HasPrefix(p[i:], m[0]) {
				if rng, ok := dotnetBlocks[m[1]]; ok {
					if inClass {
						b.WriteString(rng)
					} else {
						b.WriteString("[" + rng + "]")
					}
					i += len(m[0]) - 1
					continue
				}
			}
			b.WriteByte(c)
			b.WriteByte(p[i+1])
			i++
			continue
		}
		switch c {
		case '[':
			inClass = true
		case ']':
			inClass = false
		}
		b.WriteByte(c)
	}
	return b.String()
}
