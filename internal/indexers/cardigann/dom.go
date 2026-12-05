package cardigann

import (
	"html"
	"strings"
)

// Node is an element or text in a parsed HTML document. The parser is
// tolerant in the way browsers are about the things indexer sites get wrong:
// unclosed <p>, <li>, <td> and <tr>, stray end tags, and tables without
// <tbody> (one is inserted, as a browser does, so "table > tbody > tr"
// selectors written against a browser's view still match).
type Node struct {
	Tag      string // lower case; "" for text, "#document" for the root
	Attrs    []Attr
	Text     string // text nodes only (entities decoded)
	Parent   *Node
	Children []*Node
}

// Attr is one attribute (name lower-cased, value entity-decoded).
type Attr struct{ Name, Value string }

// IsElement reports whether n is an element (not text or the document).
func (n *Node) IsElement() bool { return n.Tag != "" && n.Tag != "#document" }

// Attr returns an attribute's value and whether it is present.
func (n *Node) Attr(name string) (string, bool) {
	for _, a := range n.Attrs {
		if a.Name == name {
			return a.Value, true
		}
	}
	return "", false
}

// TextContent is all text inside n, as a browser's textContent.
func (n *Node) TextContent() string {
	var b strings.Builder
	var walk func(*Node)
	walk = func(x *Node) {
		if x.Tag == "" {
			b.WriteString(x.Text)
			return
		}
		if x.Tag == "br" {
			b.WriteString("\n")
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(n)
	return b.String()
}

// OwnText is the text directly inside n.
func (n *Node) OwnText() string {
	var b strings.Builder
	for _, c := range n.Children {
		if c.Tag == "" {
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

// Elements returns n's element children.
func (n *Node) Elements() []*Node {
	var out []*Node
	for _, c := range n.Children {
		if c.IsElement() {
			out = append(out, c)
		}
	}
	return out
}

// Remove detaches n from its parent.
func (n *Node) Remove() {
	if n.Parent == nil {
		return
	}
	kids := n.Parent.Children
	for i, c := range kids {
		if c == n {
			n.Parent.Children = append(kids[:i:i], kids[i+1:]...)
			break
		}
	}
	n.Parent = nil
}

// Clone deep-copies n (without its parent), so a row can be edited
// (selectors with "remove") without changing the document.
func (n *Node) Clone() *Node {
	c := &Node{Tag: n.Tag, Text: n.Text, Attrs: append([]Attr(nil), n.Attrs...)}
	for _, k := range n.Children {
		kc := k.Clone()
		kc.Parent = c
		c.Children = append(c.Children, kc)
	}
	return c
}

// OuterHTML renders n back to HTML (for debugging and "html" fields).
func (n *Node) OuterHTML() string {
	var b strings.Builder
	n.render(&b)
	return b.String()
}

// InnerHTML renders n's children.
func (n *Node) InnerHTML() string {
	var b strings.Builder
	for _, c := range n.Children {
		c.render(&b)
	}
	return b.String()
}

func (n *Node) render(b *strings.Builder) {
	if n.Tag == "" {
		b.WriteString(html.EscapeString(n.Text))
		return
	}
	if n.Tag == "#document" {
		for _, c := range n.Children {
			c.render(b)
		}
		return
	}
	b.WriteString("<" + n.Tag)
	for _, a := range n.Attrs {
		b.WriteString(" " + a.Name + `="` + html.EscapeString(a.Value) + `"`)
	}
	b.WriteString(">")
	if voidElements[n.Tag] {
		return
	}
	for _, c := range n.Children {
		c.render(b)
	}
	b.WriteString("</" + n.Tag + ">")
}

var voidElements = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true, "input": true,
	"link": true, "meta": true, "param": true, "source": true, "track": true, "wbr": true,
}

var rawText = map[string]bool{"script": true, "style": true, "textarea": true, "title": true}

// closedBy lists, for an open element, the start tags that close it
// implicitly (HTML's optional end tags).
var closedBy = map[string]map[string]bool{
	"p":        set("p", "div", "ul", "ol", "table", "h1", "h2", "h3", "h4", "h5", "h6", "pre", "form", "blockquote", "dl", "section", "article", "header", "footer", "nav", "hr"),
	"li":       set("li"),
	"dt":       set("dt", "dd"),
	"dd":       set("dt", "dd"),
	"option":   set("option", "optgroup"),
	"tr":       set("tr", "tbody", "thead", "tfoot"),
	"td":       set("td", "th", "tr", "tbody", "thead", "tfoot"),
	"th":       set("td", "th", "tr", "tbody", "thead", "tfoot"),
	"thead":    set("tbody", "tfoot"),
	"tbody":    set("tbody", "tfoot", "thead"),
	"tfoot":    set("tbody"),
	"optgroup": set("optgroup"),
}

func set(xs ...string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}

// boundary elements stop the search for an element to close implicitly
// (a <li> inside a nested <ul> doesn't close the outer list's <li>).
var boundary = set("table", "ul", "ol", "dl", "select", "div", "body", "html", "td", "th")

// ParseHTML parses a document. It never fails: anything unparseable is text.
func ParseHTML(src string) *Node {
	doc := &Node{Tag: "#document"}
	stack := []*Node{doc}
	cur := func() *Node { return stack[len(stack)-1] }
	appendNode := func(n *Node) {
		p := cur()
		n.Parent = p
		p.Children = append(p.Children, n)
	}
	addText := func(t string) {
		if t == "" {
			return
		}
		appendNode(&Node{Text: html.UnescapeString(t)})
	}
	popTo := func(i int) { stack = stack[:i] }
	i := 0
	for i < len(src) {
		lt := strings.IndexByte(src[i:], '<')
		if lt < 0 {
			addText(src[i:])
			break
		}
		addText(src[i : i+lt])
		i += lt
		rest := src[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			end := strings.Index(rest[4:], "-->")
			if end < 0 {
				i = len(src)
			} else {
				i += 4 + end + 3
			}
			continue
		case strings.HasPrefix(rest, "<![CDATA["):
			end := strings.Index(rest, "]]>")
			if end < 0 {
				addText(rest[9:])
				i = len(src)
			} else {
				appendNode(&Node{Text: rest[9:end]})
				i += end + 3
			}
			continue
		case strings.HasPrefix(rest, "<!") || strings.HasPrefix(rest, "<?"):
			end := strings.IndexByte(rest, '>')
			if end < 0 {
				i = len(src)
			} else {
				i += end + 1
			}
			continue
		case strings.HasPrefix(rest, "</"):
			end := strings.IndexByte(rest, '>')
			if end < 0 {
				addText(rest)
				i = len(src)
				continue
			}
			name := strings.ToLower(strings.TrimSpace(rest[2:end]))
			if sp := strings.IndexAny(name, " \t\n\r/"); sp >= 0 {
				name = name[:sp]
			}
			i += end + 1
			for j := len(stack) - 1; j > 0; j-- {
				if stack[j].Tag == name {
					popTo(j)
					break
				}
				// an end tag never closes past a table boundary it isn't in
				if name != "table" && (stack[j].Tag == "table") && !strings.HasPrefix(name, "t") {
					break
				}
			}
			continue
		}
		// start tag
		if len(rest) < 2 || !isNameStart(rest[1]) {
			addText("<")
			i++
			continue
		}
		name, attrs, selfClose, n := parseStartTag(rest)
		i += n
		// implicit closes
		for {
			top := cur()
			if cb, ok := closedBy[top.Tag]; ok && cb[name] {
				popTo(len(stack) - 1)
				continue
			}
			// a block element closes an open <p> further up (but not past a boundary)
			if closedBy["p"][name] {
				found := -1
				for j := len(stack) - 1; j > 0; j-- {
					if stack[j].Tag == "p" {
						found = j
						break
					}
					if boundary[stack[j].Tag] {
						break
					}
				}
				if found > 0 {
					popTo(found)
					continue
				}
			}
			if name == "li" || name == "dt" || name == "dd" || name == "option" {
				found := -1
				for j := len(stack) - 1; j > 0; j-- {
					t := stack[j].Tag
					if t == name || (name != "li" && name != "option" && (t == "dt" || t == "dd")) {
						found = j
						break
					}
					if boundary[t] {
						break
					}
				}
				if found > 0 {
					popTo(found)
					continue
				}
			}
			if name == "tr" || name == "td" || name == "th" || name == "tbody" || name == "thead" || name == "tfoot" {
				// close up to the enclosing table section
				found := -1
				for j := len(stack) - 1; j > 0; j-- {
					t := stack[j].Tag
					if t == "table" {
						break
					}
					if (name == "tr" && t == "tr") || ((name == "td" || name == "th") && (t == "td" || t == "th")) ||
						((name == "tbody" || name == "thead" || name == "tfoot") && (t == "tbody" || t == "thead" || t == "tfoot" || t == "tr")) {
						found = j
					}
				}
				if found > 0 {
					popTo(found)
					continue
				}
			}
			break
		}
		if name == "tr" && cur().Tag == "table" {
			tb := &Node{Tag: "tbody"}
			appendNode(tb)
			stack = append(stack, tb)
		}
		if (name == "td" || name == "th") && (cur().Tag == "table" || cur().Tag == "tbody" || cur().Tag == "thead" || cur().Tag == "tfoot") {
			if cur().Tag == "table" {
				tb := &Node{Tag: "tbody"}
				appendNode(tb)
				stack = append(stack, tb)
			}
			tr := &Node{Tag: "tr"}
			appendNode(tr)
			stack = append(stack, tr)
		}
		el := &Node{Tag: name, Attrs: attrs}
		appendNode(el)
		if selfClose || voidElements[name] {
			continue
		}
		if rawText[name] {
			closeTag := "</" + name
			end := indexFold(src[i:], closeTag)
			body := src[i:]
			if end >= 0 {
				body = src[i : i+end]
			}
			if body != "" {
				t := body
				if name == "title" || name == "textarea" {
					t = html.UnescapeString(t)
				}
				el.Children = append(el.Children, &Node{Text: t, Parent: el})
			}
			if end < 0 {
				i = len(src)
			} else {
				i += end
				gt := strings.IndexByte(src[i:], '>')
				if gt < 0 {
					i = len(src)
				} else {
					i += gt + 1
				}
			}
			continue
		}
		stack = append(stack, el)
	}
	return doc
}

func isNameStart(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// indexFold is the byte offset in s of sub, ignoring ASCII case (sub is an
// end tag), or -1. It compares in place: an offset into a lower-cased copy
// was wrong once s held bytes that aren't valid UTF-8 (each becomes a
// 3-byte U+FFFD), so the parser skipped the results table or sliced past
// the end and panicked (field notes item 132, R8-1).
func indexFold(s, sub string) int {
	if sub == "" {
		return 0
	}
	for i := 0; i+len(sub) <= len(s); {
		j := strings.IndexByte(s[i:], sub[0])
		if j < 0 || i+j+len(sub) > len(s) {
			return -1
		}
		i += j
		if asciiEqualFold(s[i:i+len(sub)], sub) {
			return i
		}
		i++
	}
	return -1
}

func asciiEqualFold(a, b string) bool {
	for k := 0; k < len(a); k++ {
		x, y := a[k], b[k]
		if 'A' <= x && x <= 'Z' {
			x += 'a' - 'A'
		}
		if 'A' <= y && y <= 'Z' {
			y += 'a' - 'A'
		}
		if x != y {
			return false
		}
	}
	return true
}

// parseStartTag reads "<name attrs…>" and returns the bytes consumed.
func parseStartTag(s string) (name string, attrs []Attr, selfClose bool, n int) {
	i := 1
	for i < len(s) && !isSpace(s[i]) && s[i] != '>' && s[i] != '/' {
		i++
	}
	name = strings.ToLower(s[1:i])
	for i < len(s) {
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '>' {
			return name, attrs, selfClose, i + 1
		}
		if s[i] == '/' {
			selfClose = true
			i++
			continue
		}
		selfClose = false
		start := i
		for i < len(s) && !isSpace(s[i]) && s[i] != '=' && s[i] != '>' && (s[i] != '/' || i+1 >= len(s) || s[i+1] != '>') {
			i++
		}
		an := strings.ToLower(s[start:i])
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		val := ""
		if i < len(s) && s[i] == '=' {
			i++
			for i < len(s) && isSpace(s[i]) {
				i++
			}
			if i < len(s) && (s[i] == '"' || s[i] == '\'') {
				q := s[i]
				end := strings.IndexByte(s[i+1:], q)
				if end < 0 {
					val = s[i+1:]
					i = len(s)
				} else {
					val = s[i+1 : i+1+end]
					i += end + 2
				}
			} else {
				vs := i
				for i < len(s) && !isSpace(s[i]) && s[i] != '>' {
					i++
				}
				val = s[vs:i]
			}
		}
		if an != "" {
			attrs = append(attrs, Attr{Name: an, Value: html.UnescapeString(val)})
		}
	}
	return name, attrs, selfClose, len(s)
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
