package parser

import (
	"html"
	"strings"
)

// typography maps typographic dashes and quotes to their ASCII forms, so
// "Artist – Album", "Artist — Album" and "Man’s" read like "Artist -
// Album" and "Man's" (field-notes item 15).
var typography = strings.NewReplacer(
	"‐", "-", // hyphen
	"‑", "-", // non-breaking hyphen
	"‒", "-", // figure dash
	"–", "-", // en dash
	"—", "-", // em dash
	"―", "-", // horizontal bar
	"−", "-", // minus sign
	"‘", "'", // left single quote
	"’", "'", // right single quote / apostrophe
	"‚", "'", // low single quote
	"‛", "'", // reversed single quote
	"′", "'", // prime
	"´", "'", // acute accent used as an apostrophe
	"“", `"`, // left double quote
	"”", `"`, // right double quote
	"„", `"`, // low double quote
	" ", " ", // no-break space
	" ", " ", // thin space
	" ", " ", // narrow no-break space
)

// NormalizeText prepares a release name for parsing: it decodes HTML
// entities left in by an indexer ("&ndash;", "&rsquo;", "&amp;") and
// maps typographic dashes, quotes and spaces to ASCII. Release.Raw keeps
// the name as it came.
func NormalizeText(s string) string {
	if strings.IndexByte(s, '&') >= 0 {
		s = html.UnescapeString(s)
	}
	return typography.Replace(s)
}
