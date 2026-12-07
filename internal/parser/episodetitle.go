package parser

import (
	"regexp"
	"strings"
	"unicode"
)

// episodeTitleWord is one word of an episode name's tokens.
var episodeTitleWord = regexp.MustCompile(`[\p{L}\p{N}']+`)

// episodeTitleConnectors are the small words an episode title holds in
// lower case ("Spit and Polish").
var episodeTitleConnectors = map[string]bool{
	"a": true, "an": true, "and": true, "the": true, "of": true, "in": true, "on": true, "to": true,
	"for": true, "at": true, "by": true, "with": true, "or": true, "vs": true,
}

// episodeTitleTagFollowers mark the word before them as a language tag
// ("German.DL").
var episodeTitleTagFollowers = map[string]bool{"dl": true, "ml": true, "dub": true, "dubbed": true, "sub": true, "subbed": true}

// maskEpisodeTitle hides the episode title in the part of an episode name
// after its numbering, as films mask their title, so its words aren't read
// as tags: "The.Chinese.Restaurant" isn't Chinese, "Going.Dutch" isn't
// Dutch and "Free.Sample" isn't a sample (audit R1-5). The episode title is
// the leading run of Title Case words (and small lower-case words) before
// the first tag (1080p, WEB, GERMAN, DL…). Scene language tags are written
// in capitals (GERMAN, iTALiAN), so they end the run. A Title Case word is
// still a tag when it is the run's only word ("S01E05.German.1080p"), is
// followed by DL, ML, Dubbed or Subbed ("Pilot.German.DL"), or is a
// language that ends the run when no other language tag follows
// ("Pilot.German.720p", item 158 Q-1): a dub read as the original language
// is downloaded, while a title read as a language ("Going.Dutch.1080p") is
// only turned down. A language after a small word ("Spit.and.Polish") is
// the title's. A capital A is a small word too ("A Proper Send Off").
func maskEpisodeTitle(tokens string) string { return maskEpisodeTitleWords(tokens, false) }

// maskEpisodeRevisionTitle is maskEpisodeTitle for reading the revision: a
// word of the episode's title isn't a proper or a repack ("A Proper Send
// Off"), but one is a tag where a tag goes: ending the run
// ("S01E01.Pilot.Proper.720p"), as a film title's last word is (parse), or
// before another tag written in Title Case ("Proper.Bluray",
// "Repack.Uncensored", "Repack-Ntb"; revisionTagAt).
func maskEpisodeRevisionTitle(tokens string) string { return maskEpisodeTitleWords(tokens, true) }

func maskEpisodeTitleWords(tokens string, keepLastRevision bool) string {
	locs := episodeTitleWord.FindAllStringIndex(tokens, -1)
	end, titled := 0, 0
	for end < len(locs) {
		w := tokens[locs[end][0]:locs[end][1]]
		switch {
		case titleCase(w):
			titled++
		case episodeTitleConnectors[w], w == "A":
		default:
			goto done
		}
		end++
	}
done:
	tag := -1 // a language ending the run, read as a tag
	if end >= 2 && end < len(locs) {
		w, before := tokens[locs[end-1][0]:locs[end-1][1]], tokens[locs[end-2][0]:locs[end-2][1]]
		if titleCase(w) && !episodeTitleConnectors[before] && namesLanguage(w) && !namesLanguage(tokens[locs[end][0]:]) {
			tag = end - 1
			titled--
		}
	}
	if titled < 2 {
		return tokens
	}
	runLast := end - 1 // the run's last word, before a language read as a tag
	if tag == runLast {
		runLast--
	}
	var b strings.Builder
	last := 0
	for i := 0; i < end; i++ {
		w := tokens[locs[i][0]:locs[i][1]]
		if !titleCase(w) || i == tag {
			continue
		}
		if keepLastRevision && (properRe.is(w) || repackRe.is(w)) && (i == runLast || revisionTagAt(tokens, locs, i+1)) {
			continue
		}
		if i+1 < len(locs) && episodeTitleTagFollowers[strings.ToLower(tokens[locs[i+1][0]:locs[i+1][1]])] {
			continue
		}
		b.WriteString(tokens[last:locs[i][0]])
		b.WriteString("Title")
		last = locs[i][1]
	}
	b.WriteString(tokens[last:])
	return b.String()
}

// namesLanguage reports whether an episode name's words name a language.
func namesLanguage(s string) bool {
	for _, l := range ParseEpisodeLanguages("." + s + ".") {
		if l != LangUnknown {
			return true
		}
	}
	return false
}

// titleCase reports a word like "Chinese": a capital, then lower case
// letters (an apostrophe allowed), at least two letters.
func titleCase(w string) bool {
	rs := []rune(w)
	if len(rs) < 2 || !unicode.IsUpper(rs[0]) {
		return false
	}
	for _, r := range rs[1:] {
		if !unicode.IsLower(r) && r != '\'' {
			return false
		}
	}
	return true
}
