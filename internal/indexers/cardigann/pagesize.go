package cardigann

import "strings"

// pageSize is a release's size as its page gives it: the size field's
// text, read. It is 0 (unknown) when the text is the definition's own
// stand-in rather than the page's: about a hundred bundled definitions
// fill the size from a constant (showRSS's text "512 MB" for every
// release) or a default for when the page has none (EZTV's and the
// NexusPHP sites' "512MB"). Read as a real size, a stand-in passed every
// size rule for whatever the release really weighs. standIn says which it
// was, for the log.
func (e *Engine) pageSize(text string) (size int64, words string, standIn bool) {
	if text != "" && e.standIn(text) {
		return 0, text, true
	}
	return ParseSize(text), text, false
}

// standIn reports whether text is what the definition's size field gives
// with no page at all: its text or default rendered with no results.
func (e *Engine) standIn(text string) bool {
	for _, f := range e.Def.Search.Fields {
		if f.Name != "size" {
			continue
		}
		for _, t := range []*string{f.Text, f.Default} {
			if t == nil {
				continue
			}
			vars := e.baseVars()
			vars["Result"] = map[string]any{}
			if c, err := Render(*t, vars); err == nil && strings.TrimSpace(c) == text {
				return true
			}
		}
	}
	return false
}
