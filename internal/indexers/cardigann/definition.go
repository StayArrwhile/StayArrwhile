// Package cardigann runs Cardigann YAML indexer definitions: the format
// Jackett and Prowlarr use for sites without a Newznab/Torznab API. A
// definition describes the site's login, its search pages, how to read
// result rows (CSS selectors for HTML, paths for JSON) and how to find the
// download link.
package cardigann

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Definition is one site's YAML definition.
type Definition struct {
	ID           string    `yaml:"id"`
	Name         string    `yaml:"name"`
	Description  string    `yaml:"description"`
	Language     string    `yaml:"language"`
	Type         string    `yaml:"type"` // public | semi-private | private
	Encoding     string    `yaml:"encoding"`
	Links        []string  `yaml:"links"`
	LegacyLinks  []string  `yaml:"legacylinks"`
	RequestDelay float64   `yaml:"requestDelay"`
	Caps         Caps      `yaml:"caps"`
	Settings     []Setting `yaml:"settings"`
	Login        *Login    `yaml:"login"`
	Search       Search    `yaml:"search"`
	Download     *Download `yaml:"download"`
	// FlareSolverr is StayArrwhile's own key: the site is behind a
	// browser challenge, so it needs FlareSolverr (item 63).
	FlareSolverr bool `yaml:"flaresolverr"`

	// Source is "bundled" or "user"; File is where it came from.
	Source string `yaml:"-"`
	File   string `yaml:"-"`
}

// Caps lists the site's categories and search modes.
type Caps struct {
	CategoryMappings []CatMap            `yaml:"categorymappings"`
	Categories       map[string]string   `yaml:"categories"` // older form: site id → standard name
	Modes            map[string][]string `yaml:"modes"`
	AllowRawSearch   bool                `yaml:"allowrawsearch"`
}

// CatMap maps a site category to a standard one.
type CatMap struct {
	ID      string `yaml:"id"`
	Cat     string `yaml:"cat"`
	Desc    string `yaml:"desc"`
	Default bool   `yaml:"default"`
}

// Setting is a field the owner fills in for this indexer.
type Setting struct {
	Name    string            `yaml:"name"`
	Type    string            `yaml:"type"` // text | password | checkbox | select | multi-select | info…
	Label   string            `yaml:"label"`
	Default any               `yaml:"default"`
	Options OrderedMap        `yaml:"options"`
	Extra   map[string]string `yaml:"-"`
}

// NeedsFlareSolverr reports whether the site sits behind a browser
// challenge: StayArrwhile's own key says so (item 63), or Prowlarr's
// definition carries its info_flaresolverr note (item 62).
func (d *Definition) NeedsFlareSolverr() bool {
	if d.FlareSolverr {
		return true
	}
	for _, s := range d.Settings {
		if s.Type == "info_flaresolverr" {
			return true
		}
	}
	return false
}

// TakesCookie reports whether the owner can hand the site a cookie from
// their browser: it signs in with one, or its sign-in shows a captcha
// StayArrwhile can't answer, so a browser's cookie stands in for the
// session (item 62).
func (d *Definition) TakesCookie() bool {
	return d.Login != nil && (d.Login.Method == "cookie" || d.Login.Captcha != nil)
}

// Secret reports whether a setting holds a password, cookie or key.
func (s Setting) Secret() bool {
	n := strings.ToLower(s.Name)
	return s.Type == "password" || n == "cookie" || n == "apikey" || n == "passkey" || n == "pid" || n == "rsskey" ||
		n == "password" || strings.HasSuffix(n, "token")
}

// Login describes how to sign in.
type Login struct {
	Path              string                   `yaml:"path"`
	SubmitPath        string                   `yaml:"submitpath"`
	Method            string                   `yaml:"method"` // post | form | cookie | get
	Form              string                   `yaml:"form"`
	Cookies           []string                 `yaml:"cookies"`
	Inputs            OrderedMap               `yaml:"inputs"`
	SelectorInputs    map[string]SelectorBlock `yaml:"selectorinputs"`
	GetSelectorInputs map[string]SelectorBlock `yaml:"getselectorinputs"`
	Error             []ErrorBlock             `yaml:"error"`
	Test              *PageTest                `yaml:"test"`
	Captcha           *Captcha                 `yaml:"captcha"`
	Headers           map[string]StringList    `yaml:"headers"`
}

// PageTest checks that a page shows a selector (signed-in check).
type PageTest struct {
	Path     string `yaml:"path"`
	Selector string `yaml:"selector"`
}

// Captcha is a login captcha StayArrwhile can't answer: it asks the owner
// for a cookie instead ("needs you").
type Captcha struct {
	Type     string `yaml:"type"`
	Selector string `yaml:"selector"`
	Input    string `yaml:"input"`
}

// ErrorBlock detects an error message on a page.
type ErrorBlock struct {
	Path     string         `yaml:"path"`
	Selector string         `yaml:"selector"`
	Message  *SelectorBlock `yaml:"message"`
}

// Search describes the search requests and how to read results.
type Search struct {
	Path            string                `yaml:"path"`
	Paths           []SearchPath          `yaml:"paths"`
	Headers         map[string]StringList `yaml:"headers"`
	Inputs          OrderedMap            `yaml:"inputs"`
	KeywordsFilters []Filter              `yaml:"keywordsfilters"`
	Error           []ErrorBlock          `yaml:"error"`
	Rows            Rows                  `yaml:"rows"`
	Fields          Fields                `yaml:"fields"`
}

// SearchPath is one request of a search.
type SearchPath struct {
	Path           string     `yaml:"path"`
	Method         string     `yaml:"method"`
	Inputs         OrderedMap `yaml:"inputs"`
	InheritInputs  *bool      `yaml:"inheritinputs"`
	Categories     []string   `yaml:"categories"`
	FollowRedirect bool       `yaml:"followredirect"`
	Response       struct {
		Type             string `yaml:"type"` // html (default) | json
		NoResultsMessage string `yaml:"noResultsMessage"`
	} `yaml:"response"`
}

// Rows selects the result rows.
type Rows struct {
	Selector    string         `yaml:"selector"`
	After       int            `yaml:"after"`
	Remove      string         `yaml:"remove"`
	DateHeaders *SelectorBlock `yaml:"dateheaders"`
	Count       *SelectorBlock `yaml:"count"`
	Multiple    bool           `yaml:"multiple"`
	Attribute   string         `yaml:"attribute"`
	Filters     []Filter       `yaml:"filters"`

	MissingAttributeEqualsNoResults bool `yaml:"missingAttributeEqualsNoResults"`
}

// SelectorBlock reads one value.
type SelectorBlock struct {
	Selector          string     `yaml:"selector"`
	Optional          bool       `yaml:"optional"`
	Default           *string    `yaml:"default"`
	Text              *string    `yaml:"text"`
	Attribute         string     `yaml:"attribute"`
	Remove            string     `yaml:"remove"`
	Filters           []Filter   `yaml:"filters"`
	Case              OrderedMap `yaml:"case"`
	UseBeforeResponse bool       `yaml:"usebeforeresponse"`
}

// Field is a named SelectorBlock (fields run in order; later ones can use
// earlier results as .Result.name).
type Field struct {
	Name string
	SelectorBlock
}

// Fields keeps the YAML order.
type Fields []Field

// UnmarshalYAML reads a mapping in order.
func (f *Fields) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("fields must be a mapping")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		var sb SelectorBlock
		if err := n.Content[i+1].Decode(&sb); err != nil {
			return fmt.Errorf("field %s: %w", n.Content[i].Value, err)
		}
		*f = append(*f, Field{Name: n.Content[i].Value, SelectorBlock: sb})
	}
	return nil
}

// Download describes how to turn a result into a .torrent or magnet.
type Download struct {
	Selectors []SelectorBlock       `yaml:"selectors"`
	Method    string                `yaml:"method"`
	Before    *Before               `yaml:"before"`
	InfoHash  *InfoHash             `yaml:"infohash"`
	Headers   map[string]StringList `yaml:"headers"`
}

// Before is a request made before the download.
type Before struct {
	Path         string         `yaml:"path"`
	Method       string         `yaml:"method"`
	Inputs       OrderedMap     `yaml:"inputs"`
	PathSelector *SelectorBlock `yaml:"pathselector"`
}

// InfoHash builds a magnet link from a hash and title on the details page.
type InfoHash struct {
	Hash  SelectorBlock `yaml:"hash"`
	Title SelectorBlock `yaml:"title"`
}

// OrderedMap is a YAML mapping that keeps its order.
type OrderedMap []KV

// KV is one entry.
type KV struct{ Key, Value string }

// UnmarshalYAML reads scalars in order.
func (m *OrderedMap) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return errors.New("expected a mapping")
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		*m = append(*m, KV{n.Content[i].Value, n.Content[i+1].Value})
	}
	return nil
}

// Get returns a value by key.
func (m OrderedMap) Get(k string) (string, bool) {
	for _, kv := range m {
		if kv.Key == k {
			return kv.Value, true
		}
	}
	return "", false
}

// StringList accepts a scalar or a list.
type StringList []string

// UnmarshalYAML reads either form.
func (s *StringList) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		*s = []string{n.Value}
		return nil
	}
	var l []string
	if err := n.Decode(&l); err != nil {
		return err
	}
	*s = l
	return nil
}

// Parse reads and checks a definition.
func Parse(data []byte) (*Definition, error) {
	var d Definition
	err := yaml.Unmarshal(data, &d)
	if err != nil && strings.Contains(err.Error(), "unknown escape character") {
		// YAML 1.2 allows "\/" in double-quoted scalars (as JSON does); yaml.v3 doesn't.
		d = Definition{}
		err = yaml.Unmarshal(unescapeSlashes(data), &d)
	}
	if err != nil {
		return nil, fmt.Errorf("not valid YAML: %w", err)
	}
	if err := d.validate(); err != nil {
		return nil, err
	}
	return &d, nil
}

func (d *Definition) validate() error {
	switch {
	case d.ID == "":
		return errors.New("it has no id")
	case d.Name == "":
		return errors.New("it has no name")
	case len(d.Links) == 0:
		return errors.New("it has no links (the site's address)")
	case d.Search.Path == "" && len(d.Search.Paths) == 0:
		return errors.New("it has no search path")
	case d.Search.Rows.Selector == "":
		return errors.New("it has no rows selector")
	case len(d.Search.Fields) == 0:
		return errors.New("it reads no fields from the results")
	}
	has := map[string]bool{}
	for _, f := range d.Search.Fields {
		has[f.Name] = true
	}
	if !has["title"] || (!has["download"] && !has["magnet"] && !has["infohash"] && !has["details"]) {
		return errors.New("its fields need a title and a download, magnet or infohash")
	}
	// Selectors must compile (HTML responses only).
	html := true
	for _, p := range d.paths() {
		if strings.EqualFold(p.Response.Type, "json") {
			html = false
		}
	}
	if html {
		if _, err := compileT(d.Search.Rows.Selector, map[string]any{"Config": map[string]any{}, "Query": map[string]any{}, "Result": map[string]any{}}); err != nil {
			return err
		}
		for _, f := range d.Search.Fields {
			if f.Selector != "" && !strings.Contains(f.Selector, "{{") {
				if _, err := Compile(f.Selector); err != nil {
					return fmt.Errorf("field %s: %w", f.Name, err)
				}
			}
		}
	}
	if d.Login != nil {
		switch d.Login.Method {
		case "", "post", "form", "cookie", "get", "oneurl":
		default:
			return fmt.Errorf("login method %q isn't supported", d.Login.Method)
		}
	}
	for _, f := range d.Search.Fields {
		for _, fl := range f.Filters {
			if _, err := applyFilter("", fl, zeroTime, nil); err != nil && strings.HasPrefix(err.Error(), "unknown filter") {
				return fmt.Errorf("field %s: %w", f.Name, err)
			}
		}
	}
	return nil
}

func (d *Definition) paths() []SearchPath {
	if len(d.Search.Paths) > 0 {
		return d.Search.Paths
	}
	return []SearchPath{{Path: d.Search.Path}}
}

// Modes returns the search modes (search is always there).
func (d *Definition) Modes() map[string][]string {
	m := map[string][]string{"search": {"q"}}
	for k, v := range d.Caps.Modes {
		m[k] = v
	}
	return m
}

// Mappings returns the category mappings in either YAML form.
func (d *Definition) Mappings() []CatMap {
	if len(d.Caps.CategoryMappings) > 0 {
		return d.Caps.CategoryMappings
	}
	keys := make([]string, 0, len(d.Caps.Categories))
	for k := range d.Caps.Categories {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]CatMap, 0, len(keys))
	for _, k := range keys {
		out = append(out, CatMap{ID: k, Cat: d.Caps.Categories[k]})
	}
	return out
}

// The definitions StayArrwhile maintains itself (own/: sites neither
// Prowlarr nor Jackett has, such as EXT, field notes item 63), under its
// licence, are built in. The Prowlarr/Indexers snapshot isn't: it ships
// beside the program as its own files, under its own licence (GPL-2.0, by
// way of Jackett), in the indexer-definitions folder (Load's bundledDir).
//
//go:embed own
var own embed.FS

// LoadProblem is a definition file that couldn't be used.
type LoadProblem struct {
	File    string `json:"file"`
	Problem string `json:"problem"`
}

// Library is the set of definitions: the shipped snapshot and
// StayArrwhile's own, plus the owner's YAML in /config/definitions (which
// wins on the same id).
type Library struct {
	Defs     map[string]*Definition
	Problems []LoadProblem
	UserDir  string
	// Missing is why the shipped definitions couldn't be read ("" when they
	// were): an indexer that uses one can't search until they're back.
	Missing string
}

// Load reads the shipped definitions in bundledDir, StayArrwhile's own,
// and the owner's in userDir ("" = none).
func Load(bundledDir, userDir string) *Library {
	lib := &Library{Defs: map[string]*Definition{}, UserDir: userDir}
	if n, err := lib.readFolder(bundledDir, "bundled"); err != nil || n == 0 {
		lib.Missing = MissingWords(bundledDir)
		lib.Problems = append(lib.Problems, LoadProblem{File: bundledDir, Problem: lib.Missing})
	}
	entries, _ := fs.ReadDir(own, "own")
	for _, e := range entries {
		if ext := strings.ToLower(filepath.Ext(e.Name())); ext != ".yml" && ext != ".yaml" {
			continue
		}
		if b, err := fs.ReadFile(own, "own/"+e.Name()); err == nil {
			lib.add(b, "bundled", e.Name())
		}
	}
	if userDir != "" {
		if _, err := lib.readFolder(userDir, "user"); err != nil && !errors.Is(err, fs.ErrNotExist) {
			lib.Problems = append(lib.Problems, LoadProblem{File: userDir, Problem: "the folder can't be read: " + err.Error()})
		}
	}
	return lib
}

// MissingWords says, in plain words, that the shipped definitions aren't in
// dir, and what to do.
func MissingWords(dir string) string {
	return fmt.Sprintf("the indexer definitions that come with StayArrwhile aren't in %s, so indexers that use one can't search. "+
		"In Docker they're part of the image: pull it again. Run any other way, set STAYARR_INDEXER_DEFINITIONS to the indexer-definitions folder", dir)
}

// readFolder adds the .yml and .yaml files in dir, from source; it returns
// how many it read, and dir's own error.
func (l *Library) readFolder(dir, source string) (int, error) {
	if dir == "" {
		return 0, fs.ErrNotExist
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f.Name()))
		if f.IsDir() || (ext != ".yml" && ext != ".yaml") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name())) //nolint:gosec // the shipped folder, or the owner's
		if err != nil {
			l.Problems = append(l.Problems, LoadProblem{File: f.Name(), Problem: err.Error()})
			continue
		}
		n++
		l.add(b, source, f.Name())
	}
	return n, nil
}

func (l *Library) add(b []byte, source, file string) {
	d, err := Parse(b)
	if err != nil {
		l.Problems = append(l.Problems, LoadProblem{File: file, Problem: err.Error()})
		return
	}
	if source == "bundled" && Unverified[d.ID] && !previewed(d.ID) {
		return // not checked against the live site yet (preview.go)
	}
	d.Source, d.File = source, file
	l.Defs[d.ID] = d
}

// Get returns a definition by id.
func (l *Library) Get(id string) (*Definition, bool) {
	d, ok := l.Defs[id]
	return d, ok
}

// List returns the definitions sorted by name.
func (l *Library) List() []*Definition {
	out := make([]*Definition, 0, len(l.Defs))
	for _, d := range l.Defs {
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// unescapeSlashes turns "\/" into "/" inside double-quoted scalars only
// (in plain and single-quoted scalars a backslash is literal).
func unescapeSlashes(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inDouble, inSingle := false, false
	for i := 0; i < len(data); i++ {
		c := data[i]
		switch {
		case c == '\n':
			inSingle = false // single-quoted scalars in definitions are one line
		case inDouble && c == '\\' && i+1 < len(data):
			if data[i+1] == '/' {
				out = append(out, '/')
			} else {
				out = append(out, c, data[i+1])
			}
			i++
			continue
		case c == '"' && !inSingle:
			inDouble = !inDouble
		case c == '\'' && !inDouble:
			inSingle = !inSingle
		case c == '#' && !inDouble && !inSingle && (i == 0 || data[i-1] == ' ' || data[i-1] == '\n'):
			// a comment: copy to the end of the line untouched
			for i < len(data) && data[i] != '\n' {
				out = append(out, data[i])
				i++
			}
			i--
			continue
		}
		out = append(out, c)
	}
	return out
}
