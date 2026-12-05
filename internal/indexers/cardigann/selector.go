package cardigann

import (
	"fmt"
	"strconv"
	"strings"
)

// Selector is a compiled CSS selector list. It supports what Cardigann
// definitions use: type, *, #id, .class, attribute operators (= ^= $= *=
// ~= |= !=, with an "i" flag), the combinators " ", ">", "+" and "~",
// :first-child, :last-child, :only-child, :nth-child(an+b), :nth-last-child,
// :nth-of-type, :nth-last-of-type, :first-of-type, :last-of-type, :not(),
// :has(), :contains() (and :-soup-contains), :empty and :root.
type Selector struct {
	src  string
	list []complexSel
}

type complexSel struct {
	parts []compound // left to right
	combs []byte     // combinator before parts[i+1]: ' ', '>', '+', '~'
	// relative is set for :has(> x): the first combinator applies to the anchor.
	relative byte
}

type compound struct {
	tag   string // "" or "*" = any
	conds []cond
}

type cond func(n, scope *Node) bool

// Compile parses a selector.
func Compile(src string) (*Selector, error) {
	p := &selParser{s: strings.TrimSpace(src)}
	list, err := p.list(false)
	if err != nil {
		return nil, fmt.Errorf("selector %q: %w", src, err)
	}
	if p.i < len(p.s) {
		return nil, fmt.Errorf("selector %q: unexpected %q", src, p.s[p.i:])
	}
	return &Selector{src: src, list: list}, nil
}

// MustCompile is Compile for selectors in code.
func MustCompile(src string) *Selector {
	s, err := Compile(src)
	if err != nil {
		panic(err)
	}
	return s
}

func (s *Selector) String() string { return s.src }

// All returns the elements under root (not root itself) that match, in
// document order.
func (s *Selector) All(root *Node) []*Node {
	var out []*Node
	var walk func(*Node)
	walk = func(n *Node) {
		for _, c := range n.Children {
			if !c.IsElement() {
				continue
			}
			if s.Matches(c, root) {
				out = append(out, c)
			}
			walk(c)
		}
	}
	walk(root)
	return out
}

// First returns the first match under root, or nil.
func (s *Selector) First(root *Node) *Node {
	if all := s.All(root); len(all) > 0 {
		return all[0]
	}
	return nil
}

// Matches reports whether n matches; scope bounds ancestor searches (the
// row a field selector runs in).
func (s *Selector) Matches(n, scope *Node) bool {
	for _, c := range s.list {
		if c.matches(n, scope) {
			return true
		}
	}
	return false
}

func (c complexSel) matches(n, scope *Node) bool {
	return matchFrom(c, len(c.parts)-1, n, scope)
}

// within reports whether n can be matched as an ancestor or sibling. As in a
// browser's querySelector, the selector is matched against the whole
// document; only the result must lie inside the scope.
func within(n, _ *Node) bool {
	return n != nil && n.IsElement()
}

func matchFrom(c complexSel, i int, n, scope *Node) bool {
	if !c.parts[i].matches(n, scope) {
		return false
	}
	if i == 0 {
		return true
	}
	switch c.combs[i-1] {
	case '>':
		p := n.Parent
		return within(p, scope) && matchFrom(c, i-1, p, scope)
	case '+':
		prev := prevElement(n)
		return prev != nil && matchFrom(c, i-1, prev, scope)
	case '~':
		for prev := prevElement(n); prev != nil; prev = prevElement(prev) {
			if matchFrom(c, i-1, prev, scope) {
				return true
			}
		}
		return false
	default:
		for p := n.Parent; within(p, scope); p = p.Parent {
			if matchFrom(c, i-1, p, scope) {
				return true
			}
		}
		return false
	}
}

func (c compound) matches(n, scope *Node) bool {
	if !n.IsElement() {
		return false
	}
	if c.tag != "" && c.tag != "*" && c.tag != n.Tag {
		return false
	}
	for _, f := range c.conds {
		if !f(n, scope) {
			return false
		}
	}
	return true
}

func prevElement(n *Node) *Node {
	if n.Parent == nil {
		return nil
	}
	var prev *Node
	for _, c := range n.Parent.Children {
		if c == n {
			return prev
		}
		if c.IsElement() {
			prev = c
		}
	}
	return nil
}

// position returns n's 1-based index among its element siblings (ofType:
// among siblings with its tag), and the sibling count.
func position(n *Node, ofType bool) (idx, count int) {
	if n.Parent == nil {
		return 1, 1
	}
	for _, c := range n.Parent.Children {
		if !c.IsElement() || (ofType && c.Tag != n.Tag) {
			continue
		}
		count++
		if c == n {
			idx = count
		}
	}
	return idx, count
}

type selParser struct {
	s string
	i int
}

func (p *selParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *selParser) ws() bool {
	start := p.i
	for p.i < len(p.s) && isSpace(p.s[p.i]) {
		p.i++
	}
	return p.i > start
}

// list parses "a, b"; inside parentheses it stops at ')'.
func (p *selParser) list(nested bool) ([]complexSel, error) {
	var out []complexSel
	for {
		p.ws()
		c, err := p.complex(nested)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
		p.ws()
		if p.peek() == ',' {
			p.i++
			continue
		}
		return out, nil
	}
}

func (p *selParser) complex(nested bool) (complexSel, error) {
	var c complexSel
	if nested {
		if b := p.peek(); b == '>' || b == '+' || b == '~' {
			c.relative = b
			p.i++
			p.ws()
		}
	}
	for {
		comp, err := p.compound()
		if err != nil {
			return c, err
		}
		c.parts = append(c.parts, comp)
		hadWS := p.ws()
		b := p.peek()
		switch {
		case b == '>' || b == '+' || b == '~':
			p.i++
			p.ws()
			c.combs = append(c.combs, b)
		case b == 0 || b == ',' || b == ')':
			return c, nil
		case hadWS:
			c.combs = append(c.combs, ' ')
		default:
			return c, fmt.Errorf("unexpected %q", string(b))
		}
	}
}

func isIdent(b byte) bool {
	return b == '-' || b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= 0x80 || b == '\\'
}

func (p *selParser) ident() string {
	var b strings.Builder
	for p.i < len(p.s) && isIdent(p.s[p.i]) {
		if p.s[p.i] == '\\' && p.i+1 < len(p.s) {
			p.i++
		}
		b.WriteByte(p.s[p.i])
		p.i++
	}
	return b.String()
}

func (p *selParser) compound() (compound, error) {
	var c compound
	if p.peek() == '*' {
		c.tag = "*"
		p.i++
	} else if isIdent(p.peek()) {
		c.tag = strings.ToLower(p.ident())
	}
	for {
		switch p.peek() {
		case '#':
			p.i++
			id := p.ident()
			c.conds = append(c.conds, func(n, _ *Node) bool { v, _ := n.Attr("id"); return v == id })
		case '.':
			p.i++
			cls := p.ident()
			c.conds = append(c.conds, func(n, _ *Node) bool {
				v, _ := n.Attr("class")
				for _, f := range strings.Fields(v) {
					if f == cls {
						return true
					}
				}
				return false
			})
		case '[':
			f, err := p.attr()
			if err != nil {
				return c, err
			}
			c.conds = append(c.conds, f)
		case ':':
			f, err := p.pseudo()
			if err != nil {
				return c, err
			}
			c.conds = append(c.conds, f)
		default:
			// "a:not(.x)a:not(.y)": the type repeated after conditions, which
			// browsers' parsers used by Jackett accept; it must name the same type.
			if c.tag != "" && c.tag != "*" && len(c.conds) > 0 && isIdent(p.peek()) && p.peek() != '-' {
				start := p.i
				if t := strings.ToLower(p.ident()); t == c.tag {
					continue
				}
				p.i = start
			}
			if c.tag == "" && len(c.conds) == 0 {
				return c, fmt.Errorf("expected a selector at %q", p.s[p.i:])
			}
			return c, nil
		}
	}
}

func (p *selParser) quoted() (string, error) {
	q := p.peek()
	if q != '"' && q != '\'' {
		// unquoted value
		start := p.i
		for p.i < len(p.s) && p.s[p.i] != ']' && p.s[p.i] != ')' && !isSpace(p.s[p.i]) {
			p.i++
		}
		return p.s[start:p.i], nil
	}
	p.i++
	var b strings.Builder
	for p.i < len(p.s) && p.s[p.i] != q {
		if p.s[p.i] == '\\' && p.i+1 < len(p.s) {
			p.i++
		}
		b.WriteByte(p.s[p.i])
		p.i++
	}
	if p.i >= len(p.s) {
		return "", fmt.Errorf("unterminated string")
	}
	p.i++
	return b.String(), nil
}

func (p *selParser) attr() (cond, error) {
	p.i++ // [
	p.ws()
	name := strings.ToLower(p.ident())
	p.ws()
	op := ""
	if b := p.peek(); b == '=' {
		op = "="
		p.i++
	} else if strings.ContainsRune("^$*~|!", rune(b)) && p.i+1 < len(p.s) && p.s[p.i+1] == '=' {
		op = string(b) + "="
		p.i += 2
	}
	val := ""
	fold := false
	if op != "" {
		p.ws()
		v, err := p.quoted()
		if err != nil {
			return nil, err
		}
		val = v
		p.ws()
		if b := p.peek(); b == 'i' || b == 'I' {
			fold = true
			p.i++
			p.ws()
		} else if b == 's' || b == 'S' {
			p.i++
			p.ws()
		}
	}
	if p.peek() != ']' {
		return nil, fmt.Errorf("expected ] in attribute selector")
	}
	p.i++
	if fold {
		val = strings.ToLower(val)
	}
	return func(n, _ *Node) bool {
		v, ok := n.Attr(name)
		if op == "!=" {
			return !ok || v != val
		}
		if !ok {
			return false
		}
		if fold {
			v = strings.ToLower(v)
		}
		switch op {
		case "":
			return true
		case "=":
			return v == val
		case "^=":
			return val != "" && strings.HasPrefix(v, val)
		case "$=":
			return val != "" && strings.HasSuffix(v, val)
		case "*=":
			return val != "" && strings.Contains(v, val)
		case "~=":
			for _, f := range strings.Fields(v) {
				if f == val {
					return true
				}
			}
			return false
		case "|=":
			return v == val || strings.HasPrefix(v, val+"-")
		}
		return false
	}, nil
}

func (p *selParser) args() (string, error) {
	if p.peek() != '(' {
		return "", fmt.Errorf("expected (")
	}
	p.i++
	depth := 1
	start := p.i
	var q byte
	for p.i < len(p.s) {
		b := p.s[p.i]
		switch {
		case q != 0:
			switch b {
			case '\\':
				p.i++
			case q:
				q = 0
			}
		case b == '"' || b == '\'':
			q = b
		case b == '(':
			depth++
		case b == ')':
			depth--
			if depth == 0 {
				a := p.s[start:p.i]
				p.i++
				return a, nil
			}
		}
		p.i++
	}
	return "", fmt.Errorf("unclosed (")
}

func (p *selParser) pseudo() (cond, error) {
	p.i++ // :
	if p.peek() == ':' {
		p.i++
	}
	name := strings.ToLower(p.ident())
	switch name {
	case "first-child":
		return func(n, _ *Node) bool { i, _ := position(n, false); return i == 1 }, nil
	case "last-child":
		return func(n, _ *Node) bool { i, c := position(n, false); return i == c }, nil
	case "only-child":
		return func(n, _ *Node) bool { _, c := position(n, false); return c == 1 }, nil
	case "first-of-type":
		return func(n, _ *Node) bool { i, _ := position(n, true); return i == 1 }, nil
	case "last-of-type":
		return func(n, _ *Node) bool { i, c := position(n, true); return i == c }, nil
	case "empty":
		return func(n, _ *Node) bool {
			for _, c := range n.Children {
				if c.IsElement() || c.Text != "" {
					return false
				}
			}
			return true
		}, nil
	case "scope":
		return func(n, scope *Node) bool {
			return n == scope || (scope == nil && n.Parent != nil && n.Parent.Tag == "#document")
		}, nil
	case "root":
		return func(n, _ *Node) bool { return n.Parent != nil && n.Parent.Tag == "#document" }, nil
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type", "eq":
		a, err := p.args()
		if err != nil {
			return nil, err
		}
		if name == "eq" { // jQuery's 0-based :eq(n) among siblings
			k, err := strconv.Atoi(strings.TrimSpace(a))
			if err != nil {
				return nil, fmt.Errorf(":eq needs a number")
			}
			return func(n, _ *Node) bool { i, _ := position(n, false); return i == k+1 }, nil
		}
		A, B, err := parseNth(a)
		if err != nil {
			return nil, err
		}
		ofType := strings.HasSuffix(name, "of-type")
		last := strings.Contains(name, "last")
		return func(n, _ *Node) bool {
			i, c := position(n, ofType)
			if last {
				i = c - i + 1
			}
			return nthMatch(A, B, i)
		}, nil
	case "not", "has":
		a, err := p.args()
		if err != nil {
			return nil, err
		}
		sub := &selParser{s: strings.TrimSpace(a)}
		list, err := sub.list(name == "has")
		if err != nil {
			return nil, err
		}
		inner := &Selector{src: a, list: list}
		if name == "not" {
			return func(n, _ *Node) bool { return !inner.Matches(n, nil) }, nil
		}
		return func(n, _ *Node) bool { return hasMatch(inner, n) }, nil
	case "contains", "-soup-contains", "containsown", "-soup-contains-own":
		a, err := p.args()
		if err != nil {
			return nil, err
		}
		sp := &selParser{s: strings.TrimSpace(a)}
		txt, err := sp.quoted()
		if err != nil {
			return nil, err
		}
		own := strings.Contains(name, "own")
		return func(n, _ *Node) bool {
			if own {
				return strings.Contains(n.OwnText(), txt)
			}
			return strings.Contains(n.TextContent(), txt)
		}, nil
	}
	return nil, fmt.Errorf("unsupported pseudo-class :%s", name)
}

// hasMatch implements :has(), including relative ":has(> a)".
func hasMatch(inner *Selector, anchor *Node) bool {
	for _, c := range inner.list {
		switch c.relative {
		case '>':
			for _, k := range anchor.Elements() {
				if matchesUnder(c, k, anchor) {
					return true
				}
			}
		case '+', '~':
			sibs := anchor.Parent
			if sibs == nil {
				continue
			}
			seen := false
			for _, k := range sibs.Elements() {
				if k == anchor {
					seen = true
					continue
				}
				if seen {
					if matchesUnder(c, k, sibs) || descendantMatch(c, k, sibs) {
						return true
					}
					if c.relative == '+' {
						break
					}
				}
			}
		default:
			if descendantMatch(c, anchor, anchor) {
				return true
			}
		}
	}
	return false
}

// matchesUnder: does k (or a descendant of k) complete selector c, where c's
// first compound must be k itself.
func matchesUnder(c complexSel, k, scope *Node) bool {
	if len(c.parts) == 1 {
		return c.parts[0].matches(k, scope)
	}
	if !c.parts[0].matches(k, scope) {
		return false
	}
	rest := complexSel{parts: c.parts, combs: c.combs}
	var found bool
	var walk func(*Node)
	walk = func(n *Node) {
		for _, x := range n.Elements() {
			if found {
				return
			}
			if rest.matches(x, scope) && chainStartsAt(rest, x, k, scope) {
				found = true
				return
			}
			walk(x)
		}
	}
	walk(k)
	return found
}

// chainStartsAt is a conservative check that the match of c ending at x
// goes through k; for the selectors definitions use, matching inside k's
// subtree is enough.
func chainStartsAt(_ complexSel, x, k, _ *Node) bool {
	for p := x; p != nil; p = p.Parent {
		if p == k {
			return true
		}
	}
	return false
}

func descendantMatch(c complexSel, root, scope *Node) bool {
	var found bool
	var walk func(*Node)
	walk = func(n *Node) {
		for _, x := range n.Elements() {
			if found {
				return
			}
			if c.matches(x, scope) {
				found = true
				return
			}
			walk(x)
		}
	}
	walk(root)
	return found
}

func parseNth(a string) (int, int, error) {
	a = strings.ToLower(strings.ReplaceAll(a, " ", ""))
	switch a {
	case "odd":
		return 2, 1, nil
	case "even":
		return 2, 0, nil
	}
	if !strings.Contains(a, "n") {
		b, err := strconv.Atoi(a)
		return 0, b, err
	}
	parts := strings.SplitN(a, "n", 2)
	A := 1
	switch parts[0] {
	case "", "+":
	case "-":
		A = -1
	default:
		v, err := strconv.Atoi(parts[0])
		if err != nil {
			return 0, 0, fmt.Errorf("bad nth %q", a)
		}
		A = v
	}
	B := 0
	if parts[1] != "" {
		v, err := strconv.Atoi(parts[1])
		if err != nil {
			return 0, 0, fmt.Errorf("bad nth %q", a)
		}
		B = v
	}
	return A, B, nil
}

func nthMatch(a, b, i int) bool {
	if a == 0 {
		return i == b
	}
	d := i - b
	return d%a == 0 && d/a >= 0
}
