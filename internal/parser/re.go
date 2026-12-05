package parser

import (
	"time"

	"github.com/dlclark/regexp2"
)

// The parser ports the structure of Sonarr's and Radarr's parsers, whose
// patterns use .NET regex features (look-behind, look-ahead, named groups
// repeated within one pattern). regexp2 implements .NET semantics in pure Go.
// Every pattern has a match timeout so a hostile title can't stall a search.
const matchTimeout = 250 * time.Millisecond

type re struct{ r *regexp2.Regexp }

func mustRe(pattern string, caseSensitive ...bool) re {
	opts := regexp2.RegexOptions(regexp2.IgnoreCase)
	if len(caseSensitive) > 0 && caseSensitive[0] {
		opts = regexp2.None
	}
	r := regexp2.MustCompile(pattern, opts)
	r.MatchTimeout = matchTimeout
	return re{r}
}

// match is one regex match with convenient group access.
type match struct {
	m *regexp2.Match
	s string // the input, to turn regexp2's rune offsets into byte offsets
}

func (m match) ok() bool { return m.m != nil }

// group returns the last capture of a named group ("" if it didn't take part).
func (m match) group(name string) string {
	if m.m == nil {
		return ""
	}
	g := m.m.GroupByName(name)
	if g == nil || len(g.Captures) == 0 {
		return ""
	}
	return g.Captures[len(g.Captures)-1].String()
}

// has reports whether a named group took part in the match.
func (m match) has(name string) bool {
	if m.m == nil {
		return false
	}
	g := m.m.GroupByName(name)
	return g != nil && len(g.Captures) > 0
}

// all returns every capture of a named group, in order.
func (m match) all(name string) []string {
	if m.m == nil {
		return nil
	}
	g := m.m.GroupByName(name)
	if g == nil {
		return nil
	}
	out := make([]string, len(g.Captures))
	for i, c := range g.Captures {
		out[i] = c.String()
	}
	return out
}

// ends returns, for every capture of a named group, the rune offset just
// past it (C#'s Capture.EndIndex()).
func (m match) ends(name string) []int {
	if m.m == nil {
		return nil
	}
	g := m.m.GroupByName(name)
	if g == nil {
		return nil
	}
	out := make([]int, len(g.Captures))
	for i, c := range g.Captures {
		out[i] = c.Index + c.Length
	}
	return out
}

// end is the rune offset just past a group's last capture (0 if none).
func (m match) end(name string) int {
	e := m.ends(name)
	if len(e) == 0 {
		return 0
	}
	return e[len(e)-1]
}

// byteOffset converts a rune offset in m.s to a byte offset.
func (m match) byteOffset(runes int) int {
	n := 0
	for i := range m.s {
		if n == runes {
			return i
		}
		n++
	}
	return len(m.s)
}

// index is the byte offset where the whole match starts.
func (m match) index() int { return m.byteOffset(m.m.Index) }

// length is the byte length of the whole match.
func (m match) length() int { return m.byteOffset(m.m.Index+m.m.Length) - m.index() }

func (m match) String() string {
	if m.m == nil {
		return ""
	}
	return m.m.String()
}

func (r re) find(s string) match {
	m, err := r.r.FindStringMatch(s)
	if err != nil || m == nil {
		return match{}
	}
	return match{m, s}
}

func (r re) is(s string) bool {
	ok, err := r.r.MatchString(s)
	return err == nil && ok
}

func (r re) findAll(s string) []match {
	var out []match
	m, err := r.r.FindStringMatch(s)
	for err == nil && m != nil {
		out = append(out, match{m, s})
		m, err = r.r.FindNextMatch(m)
	}
	return out
}

func (r re) last(s string) match {
	all := r.findAll(s)
	if len(all) == 0 {
		return match{}
	}
	return all[len(all)-1]
}

func (r re) replace(s, with string) string {
	out, err := r.r.Replace(s, with, -1, -1)
	if err != nil {
		return s
	}
	return out
}
