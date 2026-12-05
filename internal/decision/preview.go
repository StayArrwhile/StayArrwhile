package decision

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Token is one piece of a release name in the score preview band.
type Token struct {
	Text string `json:"text"`
	// Kind is title | year | quality | source | codec | audio | hdr |
	// language | edition | group | other.
	Kind string `json:"kind"`
	// Formats lists the custom formats whose title pattern covers the token.
	Formats []FormatMatch `json:"formats"`
}

// Preview is the Profiles screen's live score band. It is built from the
// same Score() the engine uses for real searches, so they can't disagree.
type Preview struct {
	Title    string        `json:"title"`
	Tokens   []Token       `json:"tokens"`
	Formats  []FormatMatch `json:"formats"`
	Score    int           `json:"score"`
	Quality  string        `json:"quality"`
	Allowed  bool          `json:"allowed"`
	Verdict  string        `json:"verdict"` // accept | reject
	Reasons  []Rejection   `json:"reasons"`
	Headline string        `json:"headline"`
}

// MakePreview scores title for profile p as a film with no file on disk.
func MakePreview(ctx *Context, title string) Preview {
	item := Item{Kind: "film", OriginalLanguage: "english"}
	if ctx.Profile.Kind == "music" {
		item = Item{Kind: "album"} // music profiles preview album names (phase 8)
	}
	d := Score(ctx, item, Candidate{Title: title})
	// Only the profile's own rules apply in a preview: identity, size,
	// queue and the like need a real film.
	var reasons []Rejection
	for _, r := range d.Rejections {
		switch r.Code {
		case CodeQualityNotAllowed, CodeScoreBelowMin, CodeRequiredFormat, CodeWrongLanguage,
			CodeSample, CodePassworded, CodeHardcodedSubs, CodeDiscography:
			reasons = append(reasons, r)
		}
	}
	if reasons == nil {
		reasons = []Rejection{}
	}
	pv := Preview{
		Title: title, Formats: d.Formats, Score: d.Score, Quality: d.Quality.Name,
		Allowed: len(reasons) == 0, Reasons: reasons, Tokens: tokenize(ctx, title, d),
	}
	if pv.Allowed {
		pv.Verdict = "accept"
		pv.Headline = fmt.Sprintf("Would grab · %s · score %d", d.Quality.Name, d.Score)
	} else {
		pv.Verdict = "reject"
		pv.Headline = "Would reject · " + reasons[0].Message
	}
	return pv
}

var tokenSeps = " ._[]()"

// tokenize splits on separators (keeping hyphenated groups such as WEB-DL
// and the final -GROUP together) and tags each token.
func tokenize(ctx *Context, title string, d Decision) []Token {
	type span struct{ start, end int }
	var spans []span
	start := -1
	for i, r := range title {
		sep := strings.ContainsRune(tokenSeps, r)
		if sep {
			if start >= 0 {
				spans = append(spans, span{start, i})
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		spans = append(spans, span{start, len(title)})
	}

	// Which formats cover which bytes.
	type cover struct {
		m    FormatMatch
		span [2]int
	}
	var covers []cover
	for _, m := range d.Formats {
		for i := range ctx.Formats {
			if ctx.Formats[i].ID != m.ID {
				continue
			}
			for _, sp := range ctx.Formats[i].TitleSpans(title) {
				covers = append(covers, cover{m, sp})
			}
		}
	}

	p := d.Parsed
	titleWords := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(p.Title), func(r rune) bool { return strings.ContainsRune(tokenSeps+"-:'", r) }) {
		titleWords[w] = true
	}
	inTitle := true
	out := make([]Token, 0, len(spans))
	for _, s := range spans {
		text := title[s.start:s.end]
		if !utf8.ValidString(text) {
			continue
		}
		tk := Token{Text: text, Formats: []FormatMatch{}}
		low := strings.ToLower(text)
		switch {
		case inTitle && titleWords[strings.Trim(low, "-:'")]:
			tk.Kind = "title"
		case p.Year > 0 && text == fmt.Sprint(p.Year):
			tk.Kind = "year"
			inTitle = false
		default:
			inTitle = false
			tk.Kind = classify(low, p.ReleaseGroup, s.end == len(title))
		}
		seen := map[int]bool{}
		for _, c := range covers {
			if c.span[0] < s.end && c.span[1] > s.start && !seen[c.m.ID] {
				seen[c.m.ID] = true
				tk.Formats = append(tk.Formats, c.m)
			}
		}
		sort.Slice(tk.Formats, func(i, j int) bool { return tk.Formats[i].Score > tk.Formats[j].Score })
		out = append(out, tk)
	}
	return out
}

func classify(low, group string, last bool) string {
	switch {
	case group != "" && strings.HasSuffix(low, "-"+strings.ToLower(group)):
		return "group"
	case group != "" && last && low == strings.ToLower(group):
		return "group"
	case containsAny(low, "2160p", "1080p", "720p", "576p", "480p", "4k", "uhd"):
		return "quality"
	case containsAny(low, "bluray", "blu-ray", "remux", "web-dl", "webdl", "webrip", "web", "hdtv", "dvdrip", "bdrip", "brrip", "amzn", "nf", "dsnp", "atvp", "hmax"):
		return "source"
	case containsAny(low, "x264", "x265", "h264", "h265", "hevc", "avc", "av1", "xvid", "10bit"):
		return "codec"
	case containsAny(low, "truehd", "atmos", "dts", "ddp", "dd5", "dd+", "aac", "flac", "eac3", "ac3", "opus") || low == "5" || low == "1" || low == "7":
		return "audio"
	case containsAny(low, "hdr", "dv", "dovi", "hlg"):
		return "hdr"
	case containsAny(low, "multi", "german", "french", "truefrench", "ita", "nordic", "english", "spanish"):
		return "language"
	case containsAny(low, "proper", "repack", "real", "internal"):
		return "revision"
	case containsAny(low, "imax", "cut", "extended", "remastered", "uncut", "unrated", "edition"):
		return "edition"
	}
	return "other"
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		if s == x || strings.HasPrefix(s, x) {
			return true
		}
	}
	return false
}
