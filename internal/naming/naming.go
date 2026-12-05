// Package naming renders file-name templates such as
// "{Series Title} ({Year})/Season {season:00}/…".
//
// Phase 1 uses it for the live previews in setup and settings. Phase 2's
// renamer adds the full token set and filesystem-safe cleaning.
package naming

import (
	"fmt"
	"strconv"
	"strings"
)

// Values maps token names (case-insensitive, without braces or format) to
// their values. Numeric tokens may be int.
type Values map[string]any

// Render replaces {Token} and {token:00} with values. Unknown tokens are
// kept verbatim so the preview shows what still needs a value.
func Render(pattern string, v Values) string {
	lower := make(map[string]any, len(v))
	for k, val := range v {
		lower[strings.ToLower(k)] = val
	}
	var b strings.Builder
	for i := 0; i < len(pattern); {
		open := strings.IndexByte(pattern[i:], '{')
		if open < 0 {
			b.WriteString(pattern[i:])
			break
		}
		b.WriteString(pattern[i : i+open])
		start := i + open
		end := strings.IndexByte(pattern[start:], '}')
		if end < 0 {
			b.WriteString(pattern[start:])
			break
		}
		tok := pattern[start+1 : start+end]
		b.WriteString(renderToken(tok, lower))
		i = start + end + 1
	}
	return b.String()
}

func renderToken(tok string, v map[string]any) string {
	name, format, _ := strings.Cut(tok, ":")
	val, ok := v[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return "{" + tok + "}"
	}
	switch x := val.(type) {
	case int:
		if format != "" && strings.Trim(format, "0") == "" {
			return fmt.Sprintf("%0*d", len(format), x)
		}
		return strconv.Itoa(x)
	case string:
		return x
	default:
		return fmt.Sprint(x)
	}
}

// SampleSeries is the preview episode from the fixtures (Undertow S02E04).
var SampleSeries = Values{
	"Series Title": "Undertow", "Year": 2025, "season": 2, "episode": 4,
	"Episode Title": "Harbour Lights", "Quality Full": "WEBDL-1080p", "Release Group": "NTb",
}

// SampleFilm is the preview film from the fixtures (Glass Harbour).
var SampleFilm = Values{
	"Movie Title": "Glass Harbour", "Release Year": 2025, "Year": 2025,
	"Quality Full": "Bluray-1080p", "Edition Tags": "", "Release Group": "FLUX",
}

// Preview renders pattern with sample values and appends an extension.
func Preview(pattern string, sample Values) string {
	return Render(pattern, sample) + ".mkv"
}
