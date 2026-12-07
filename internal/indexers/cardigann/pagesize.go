package cardigann

import (
	"slices"
	"strings"
)

// pageSize is a release's size as its page gives it: the size field's
// text, read. It is 0 (unknown) when the text is the definition's own
// stand-in rather than the page's: about a hundred bundled definitions
// fill the size from a constant (showRSS's text "512 MB" for every
// release), a default for when the page has none (EZTV's and the
// NexusPHP sites' "512MB") or a case table (World-In-HD's "5GB" for every
// 1080p film). Read as a real size, a stand-in passed every size rule for
// whatever the release really weighs. standIn says which it was, for the
// log.
func (e *Engine) pageSize(text string) (size int64, words string, standIn bool) {
	if text != "" && e.standIn(text) {
		return 0, text, true
	}
	return ParseSize(text), text, false
}

// standIn reports whether text is what the definition's size field gives
// with no page at all (standIns).
func (e *Engine) standIn(text string) bool {
	return slices.Contains(e.standIns("size", 1), text)
}

// standIns are the texts field name gives with no page at all, as the
// engine reads a field (htmlValue, jsonValue): its text, filtered, and its
// default, rendered with no results, or with what the fields they read
// give with no page (byrutor's size defaults to "{{ .Result.size_rus }}"),
// depth fields deep; and every value of its case table, filtered. A case
// value is always the definition's own, never the page's: World-In-HD's
// pages have no size, and its table gives every 2160p release "20GB".
func (e *Engine) standIns(name string, depth int) []string {
	var out []string
	for _, f := range e.Def.Search.Fields {
		if f.Name != name {
			continue
		}
		results := []map[string]any{{}}
		if depth > 0 {
			for _, g := range e.Def.Search.Fields {
				if g.Name == name || !reads(f.SelectorBlock, g.Name) {
					continue
				}
				for _, v := range e.standIns(g.Name, depth-1) {
					results = append(results, map[string]any{g.Name: v})
				}
			}
		}
		for _, r := range results {
			vars := e.baseVars()
			vars["Result"] = r
			if f.Text != nil {
				if v, err := Render(*f.Text, vars); err == nil {
					out = append(out, e.filtered(v, f.Filters, vars))
				}
			}
			if f.Default != nil {
				if v, err := Render(*f.Default, vars); err == nil {
					out = append(out, strings.TrimSpace(v))
				}
			}
		}
		vars := e.baseVars()
		vars["Result"] = map[string]any{}
		for _, kv := range f.Case {
			out = append(out, e.filtered(kv.Value, f.Filters, vars))
		}
	}
	return out
}

// filtered is v through a field's filters, as the engine reads it ("" when
// they fail).
func (e *Engine) filtered(v string, fs []Filter, vars map[string]any) string {
	v, err := applyFilters(v, fs, e.now(), vars)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(v)
}

// reads reports whether a field's text or default reads field name's
// result (".Result.name", not ".Result.name_more").
func reads(sb SelectorBlock, name string) bool {
	ref := ".Result." + name
	for _, t := range []*string{sb.Text, sb.Default} {
		if t == nil {
			continue
		}
		rest := *t
		for {
			i := strings.Index(rest, ref)
			if i < 0 {
				break
			}
			rest = rest[i+len(ref):]
			if rest == "" || !identChar(rest[0]) {
				return true
			}
		}
	}
	return false
}

func identChar(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
