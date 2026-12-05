package subtitles

import "github.com/stayarrwhile/stayarrwhile/internal/mediainfo"

// The language table lives in mediainfo (v0.3.2), so the file facts and
// the subtitle service name languages the same way.

// Languages lists the codes and names, for the profile editor.
func Languages() []struct{ Code, Name string } { return mediainfo.Languages() }

// Normalize turns an ISO 639-1 or 639-2 code (any case), or an English
// language name, into the ISO 639-1 code StayArrwhile uses. "" if unknown.
func Normalize(code string) string { return mediainfo.Normalize(code) }

// LanguageName is the English name for a code ("en" → "English").
func LanguageName(code string) string { return mediainfo.LanguageName(code) }
