package cardigann

import (
	"strings"
	"testing"
)

func countTR(n *Node) int {
	c := 0
	if n.Tag == "tr" {
		c++
	}
	for _, k := range n.Children {
		c += countTR(k)
	}
	return c
}

// Field notes item 132, R8-1: a <script>, <style>, <title> or <textarea>
// holding bytes that aren't valid UTF-8 moved the end-tag search (it ran
// on a lower-cased copy, longer by two bytes for each), so the parser
// skipped the results table (0 results, recorded healthy) or sliced past
// the end and panicked, which took the whole app down.
func TestRawTextWithInvalidUTF8KeepsTheTable(t *testing.T) {
	junk := strings.Repeat("\xe9", 40)
	src := "<html><body><script>var s='" + junk + "';</script>" +
		"<table><tr><td>row1</td></tr><tr><td>row2</td></tr></table>" +
		strings.Repeat("<p>footer text here</p>", 10) + "</body></html>"
	if got := countTR(ParseHTML(src)); got != 2 {
		t.Fatalf("rows found = %d, want 2", got)
	}
}

func TestRawTextWithInvalidUTF8AtTheEndDoesntPanic(t *testing.T) {
	for _, tag := range []string{"script", "style", "title", "textarea", "SCRIPT"} {
		junk := strings.Repeat("\xe9", 20)
		src := "<html><body><table><tr><td>row1</td></tr></table><" + tag + ">var s='" + junk + "';</" + tag + "></body></html>"
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("<%s>: ParseHTML panicked: %v", tag, r)
				}
			}()
			if got := countTR(ParseHTML(src)); got != 1 {
				t.Errorf("<%s>: rows found = %d, want 1", tag, got)
			}
		}()
	}
}

func TestIndexFold(t *testing.T) {
	for _, c := range []struct {
		s, sub string
		want   int
	}{
		{"abc</SCRIPT>", "</script", 3},
		{"\xe9\xe9</Script>", "</script", 2},
		{"</scrip", "</script", -1},
		{"no end here", "</style", -1},
		{"<</style>", "</style", 1},
	} {
		if got := indexFold(c.s, c.sub); got != c.want {
			t.Errorf("indexFold(%q, %q) = %d, want %d", c.s, c.sub, got, c.want)
		}
	}
}
