package parser

import (
	"regexp"
	"strings"
	"unicode"
)

// RuTracker's way of naming music, which other trackers follow too:
// "(Genre) [Media] Artist - Album - 2022, FLAC (tracks+.cue), lossless".
// The genre and the media tag in front aren't part of the artist. And a
// Cyrillic name carries its Latin spelling beside it, "Кино - Группа крови
// (Kino - Gruppa krovi) - 1988, …": the name is the one MusicBrainz keeps,
// the spelling an aside, which the " - " inside it split in the wrong
// place.
var (
	// "- 2022, FLAC" or "- 1990-1995, MP3": the year, a comma, the format.
	trackerTrailer = regexp.MustCompile(`\s-\s(?:19|20)\d{2}(?:\s*-\s*(?:19|20)\d{2})?,\s`)
	// "[CD]", "[WEB]", "[LP]", "[TR24]", "[24/96]": a media tag, never an
	// artist's name ("[dunkelbunt]" is one, so only these words count).
	leadingMedia = regexp.MustCompile(`(?i)^(?:\[(?:cd|web|lp|vinyl|sacd|dvd-?a(?:udio)?|cassette|tape|hi-?res|tr24|blu-?ray(?: audio)?|digital|dsd\d*|\d{2}/\d{2,3})\]\s*)+`)
	// "(Rock) ", "(Post-Rock) ": a genre in front.
	leadingGenre = regexp.MustCompile(`^\([^()]{1,40}\)\s+`)
	// A bracketed aside with no Cyrillic in it, straight after Cyrillic text.
	latinAside = regexp.MustCompile(`(\p{Cyrillic})\s*\(([^()\p{Cyrillic}]*)\)`)
)

// trackerShape takes off what such names put around the artist and the
// album, before they are split. Other names pass through unchanged: a
// leading "(…)" goes only before a media tag or in front of the "- 2022,
// FLAC" shape, so an artist called "(sic) Harbour" keeps it.
func trackerShape(s string) string {
	if g := leadingGenre.FindString(s); g != "" && (leadingMedia.MatchString(s[len(g):]) || trackerTrailer.MatchString(s)) {
		s = s[len(g):]
	}
	s = s[len(leadingMedia.FindString(s)):]
	if hasCyrillic(s) {
		s = latinAside.ReplaceAllStringFunc(s, func(m string) string {
			sub := latinAside.FindStringSubmatch(m)
			if !hasLatin(sub[2]) {
				return m
			}
			return sub[1]
		})
	}
	return strings.TrimSpace(s)
}

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func hasLatin(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}
