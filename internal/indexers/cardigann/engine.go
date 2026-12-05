package cardigann

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/text/encoding/htmlindex"

	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

var zeroTime time.Time

// Engine runs one configured indexer from its definition.
type Engine struct {
	Def     *Definition
	Name    string // the indexer's name, for messages
	BaseURL string // the site address in use (one of Def.Links)
	// Config holds the owner's setting values, secrets included.
	Config map[string]string
	// Session is the cookies saved by an earlier sign-in ("a=b; c=d").
	Session string
	// SaveSession stores cookies after a sign-in (encrypted by the caller).
	SaveSession func(ctx context.Context, cookies string)
	Limiter     *httpx.Limiter
	LimitKey    string
	Now         func() time.Time

	http     *http.Client
	jar      *resetJar
	mu       sync.Mutex
	loggedIn bool
}

// LoginError is a sign-in problem, in plain words. Reason is "failed",
// "captcha" (needs the owner) or "expired" (a pasted cookie stopped working).
type LoginError struct {
	Reason string
	Msg    string
}

func (e *LoginError) Error() string { return e.Msg }

// New returns an engine using hc's transport (FlareSolverr and the SSRF
// guard live there) with its own cookie jar.
func New(def *Definition, name, base string, cfg map[string]string, hc *http.Client) *Engine {
	if base == "" && len(def.Links) > 0 {
		base = def.Links[0]
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	jar := newResetJar()
	c := *hc
	c.Jar = jar
	e := &Engine{Def: def, Name: name, BaseURL: base, Config: cfg, http: &c, jar: jar, Now: time.Now}
	if e.Config == nil {
		e.Config = map[string]string{}
	}
	return e
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *Engine) base() *url.URL {
	u, _ := url.Parse(e.BaseURL)
	return u
}

// resolve turns a definition path into a URL on the site.
func (e *Engine) resolve(ref string, against *url.URL) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.HasPrefix(ref, "magnet:") {
		return ref
	}
	if against == nil {
		against = e.base()
	}
	r, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return against.ResolveReference(r).String()
}

func parseCookieString(s string) []*http.Cookie {
	var out []*http.Cookie
	for _, part := range strings.Split(s, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || strings.TrimSpace(k) == "" {
			continue
		}
		out = append(out, &http.Cookie{Name: strings.TrimSpace(k), Value: strings.TrimSpace(v)}) //nolint:gosec // a cookie we send, not one we set
	}
	return out
}

func (e *Engine) cookieString() string {
	parts := []string{}
	for _, c := range e.jar.Cookies(e.base()) {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

// configVars are the owner's settings as templates see them: checkboxes
// are "True" or empty, selects fall back to their default.
func (e *Engine) configVars() map[string]any {
	cfg := map[string]any{}
	for _, s := range e.Def.Settings {
		v, ok := e.Config[s.Name]
		if !ok {
			v = toString(s.Default)
		}
		if s.Type == "checkbox" {
			if strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "on") {
				cfg[s.Name] = "True"
			} else {
				cfg[s.Name] = nil
			}
			continue
		}
		cfg[s.Name] = v
	}
	for k, v := range e.Config {
		if _, ok := cfg[k]; !ok {
			cfg[k] = v
		}
	}
	// Jackett's .Config.sitelink: the site address in use.
	cfg["sitelink"] = e.BaseURL
	return cfg
}

func (e *Engine) baseVars() map[string]any {
	return map[string]any{
		"Config": e.configVars(),
		"True":   "True",
		"False":  nil,
		"Today":  map[string]any{"Year": e.now().Year()},
	}
}

type page struct {
	body   []byte
	url    *url.URL
	status int
	header http.Header
}

func (p *page) doc() *Node { return ParseHTML(string(p.body)) }

// request sends one request with the session cookies.
func (e *Engine) request(ctx context.Context, method, rawURL string, form url.Values, headers map[string]StringList, vars map[string]any) (*page, error) {
	var body io.Reader
	if strings.EqualFold(method, http.MethodPost) {
		body = strings.NewReader(form.Encode())
	} else if len(form) > 0 {
		sep := "?"
		if strings.Contains(rawURL, "?") {
			sep = "&"
		}
		rawURL += sep + form.Encode()
	}
	if method == "" {
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(method), rawURL, body)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, vs := range headers {
		for _, v := range vs {
			if vars != nil {
				if r, err := Render(v, vars); err == nil {
					v = r
				}
			}
			req.Header.Add(k, v)
		}
	}
	e.pace()
	resp, err := httpx.Do(e.http, e.Limiter, e.LimitKey, req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if enc := strings.TrimSpace(e.Def.Encoding); enc != "" && !strings.EqualFold(enc, "utf-8") && !strings.EqualFold(enc, "utf8") {
		if en, err := htmlindex.Get(enc); err == nil {
			if d, err := en.NewDecoder().Bytes(b); err == nil {
				b = d
			}
		}
	}
	return &page{body: b, url: resp.Request.URL, status: resp.StatusCode, header: resp.Header}, nil
}

func (e *Engine) loginURL(p string) string { return e.resolve(p, nil) }

// onLoginPage reports whether a response landed on the sign-in page.
func (e *Engine) onLoginPage(p *page) bool {
	l := e.Def.Login
	if l == nil || l.Path == "" || l.Method == "cookie" {
		return false
	}
	lu, err := url.Parse(e.loginURL(l.Path))
	if err != nil {
		return false
	}
	return p.url != nil && p.url.Path == lu.Path && p.url.Path != "/" && p.url.Path != e.base().Path
}

// EnsureLogin signs in if the definition needs it and there's no session.
func (e *Engine) EnsureLogin(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Def.Login == nil || e.loggedIn {
		return nil
	}
	if e.Def.Login.Method != "cookie" && e.Session != "" {
		e.jar.SetCookies(e.base(), parseCookieString(e.Session))
		e.loggedIn = true
		return nil
	}
	return e.login(ctx)
}

// Relogin forgets the session and signs in again.
func (e *Engine) Relogin(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.loggedIn = false
	e.jar.reset()
	return e.login(ctx)
}

func (e *Engine) login(ctx context.Context) error {
	l := e.Def.Login
	vars := e.baseVars()
	render := func(m OrderedMap) (url.Values, error) {
		v := url.Values{}
		for _, kv := range m {
			r, err := Render(kv.Value, vars)
			if err != nil {
				return nil, err
			}
			v.Set(kv.Key, r)
		}
		return v, nil
	}
	method := strings.ToLower(l.Method)
	if method == "" {
		method = "post"
	}
	var resp *page
	switch method {
	case "cookie":
		vals, err := render(l.Inputs)
		if err != nil {
			return err
		}
		ck := vals.Get("cookie")
		if ck == "" {
			ck = e.Config["cookie"]
		}
		if strings.TrimSpace(ck) == "" {
			return &LoginError{Reason: "expired", Msg: e.Name + " signs in with a cookie, and none is set: paste the cookie from your browser into its settings"}
		}
		e.jar.SetCookies(e.base(), parseCookieString(ck))
	case "get", "oneurl":
		vals, err := render(l.Inputs)
		if err != nil {
			return err
		}
		resp, err = e.request(ctx, http.MethodGet, e.loginURL(l.Path), vals, l.Headers, vars)
		if err != nil {
			return fmt.Errorf("sign-in page: %w", err)
		}
	case "post", "form":
		landingURL := e.loginURL(l.Path)
		var landing *page
		if method == "form" || len(l.SelectorInputs) > 0 || len(l.GetSelectorInputs) > 0 || l.Captcha != nil {
			p, err := e.request(ctx, http.MethodGet, landingURL, nil, l.Headers, vars)
			if err != nil {
				return fmt.Errorf("sign-in page: %w", err)
			}
			landing = p
		}
		var doc *Node
		if landing != nil {
			doc = landing.doc()
			if c := l.Captcha; c != nil {
				sel := c.Selector
				if sel == "" {
					sel = "img[src*=captcha]"
				}
				if s, err := Compile(sel); err == nil && s.First(doc) != nil {
					return &LoginError{Reason: "captcha", Msg: e.Name + " asks for a captcha at sign-in, which StayArrwhile can't answer: sign in in your browser and paste the site's cookie into its settings"}
				}
			}
		}
		form := url.Values{}
		submit := e.loginURL(firstNonEmpty(l.SubmitPath, l.Path))
		postMethod := http.MethodPost
		if method == "form" {
			fsel := firstNonEmpty(l.Form, "form")
			s, err := Compile(fsel)
			if err != nil {
				return err
			}
			f := s.First(doc)
			if f == nil {
				return &LoginError{Reason: "failed", Msg: fmt.Sprintf("%s's sign-in page has no form matching %q; the site may have changed", e.Name, fsel)}
			}
			for _, in := range MustCompile("input, select, textarea").All(f) {
				name, _ := in.Attr("name")
				if name == "" {
					continue
				}
				typ, _ := in.Attr("type")
				typ = strings.ToLower(typ)
				if typ == "checkbox" || typ == "radio" {
					if _, on := in.Attr("checked"); !on {
						continue
					}
				}
				val, _ := in.Attr("value")
				if in.Tag == "textarea" {
					val = in.TextContent()
				}
				if in.Tag == "select" {
					if opt := MustCompile("option[selected]").First(in); opt != nil {
						val, _ = opt.Attr("value")
					}
				}
				form.Set(name, val)
			}
			if act, ok := f.Attr("action"); ok && l.SubmitPath == "" {
				submit = e.resolve(act, landing.url)
			}
			if m, ok := f.Attr("method"); ok && strings.EqualFold(m, "get") {
				postMethod = http.MethodGet
			}
		}
		vals, err := render(l.Inputs)
		if err != nil {
			return err
		}
		for k := range vals {
			form.Set(k, vals.Get(k))
		}
		for name, sb := range l.SelectorInputs {
			v, ok, err := e.htmlValue(doc, sb, vars)
			if err != nil || !ok {
				return &LoginError{Reason: "failed", Msg: fmt.Sprintf("%s's sign-in page is missing %s; the site may have changed", e.Name, name)}
			}
			form.Set(name, v)
		}
		p, err := e.request(ctx, postMethod, submit, form, l.Headers, vars)
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) && (se.Code == 401 || se.Code == 403) {
				return &LoginError{Reason: "failed", Msg: e.Name + " refused the username or password"}
			}
			return fmt.Errorf("sign in: %w", err)
		}
		resp = p
	default:
		return fmt.Errorf("login method %q isn't supported", l.Method)
	}
	if resp != nil {
		doc := resp.doc()
		for _, eb := range l.Error {
			s, err := compileT(eb.Selector, vars)
			if err != nil {
				continue
			}
			if el := s.First(doc); el != nil {
				msg := strings.TrimSpace(el.TextContent())
				if eb.Message != nil {
					if v, ok, _ := e.htmlValue(doc, *eb.Message, vars); ok {
						msg = v
					}
				}
				return &LoginError{Reason: "failed", Msg: fmt.Sprintf("%s didn't accept the sign-in: %s", e.Name, msg)}
			}
		}
	}
	if t := l.Test; t != nil && t.Path != "" {
		p, err := e.request(ctx, http.MethodGet, e.resolve(t.Path, nil), nil, l.Headers, vars)
		if err != nil {
			var se *httpx.StatusError
			if errors.As(err, &se) && (se.Code == 401 || se.Code == 403) {
				return e.loginFailed(method)
			}
			return fmt.Errorf("sign-in check: %w", err)
		}
		if e.onLoginPage(p) {
			return e.loginFailed(method)
		}
		if t.Selector != "" {
			s, err := compileT(t.Selector, vars)
			if err == nil && s.First(p.doc()) == nil {
				return e.loginFailed(method)
			}
		}
	}
	e.loggedIn = true
	if e.SaveSession != nil && method != "cookie" {
		e.SaveSession(ctx, e.cookieString())
	}
	return nil
}

func (e *Engine) loginFailed(method string) error {
	if method == "cookie" {
		return &LoginError{Reason: "expired", Msg: e.Name + "'s login cookie no longer works: sign in in your browser and paste a fresh one"}
	}
	return &LoginError{Reason: "failed", Msg: e.Name + " didn't accept the sign-in: check the username and password"}
}

// Caps describes what the definition can search.
func (e *Engine) Caps() newznab.Caps {
	modes := e.Def.Modes()
	c := newznab.Caps{Search: true, Limit: 100, LimitMax: 100, Server: e.Def.Name}
	if p, ok := modes["tv-search"]; ok {
		c.TVSearch, c.TVParams = true, lower(p)
	}
	if p, ok := modes["movie-search"]; ok {
		c.MovieSearch, c.MovieParams = true, lower(p)
	}
	if p, ok := modes["music-search"]; ok {
		c.MusicSearch, c.MusicParams = true, lower(p)
	}
	tops := map[int]*newznab.Cat{}
	var order []int
	for _, m := range e.Def.Mappings() {
		id, ok := CategoryID(m.Cat)
		if !ok {
			continue
		}
		top := parentCat(id)
		if _, ok := tops[top]; !ok {
			tops[top] = &newznab.Cat{ID: top, Name: CategoryName(top)}
			order = append(order, top)
		}
		if id != top {
			seen := false
			for _, s := range tops[top].Subs {
				seen = seen || s.ID == id
			}
			if !seen {
				tops[top].Subs = append(tops[top].Subs, newznab.Cat{ID: id, Name: CategoryName(id)})
			}
		}
	}
	for _, t := range order {
		c.Categories = append(c.Categories, *tops[t])
	}
	return c
}

func lower(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = strings.ToLower(x)
	}
	return out
}

// siteCats maps requested standard categories to the site's ids.
func (e *Engine) siteCats(cats []int) []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range e.Def.Mappings() {
		id, ok := CategoryID(m.Cat)
		if !ok {
			continue
		}
		for _, c := range cats {
			if (c == id || c == parentCat(id) && c%1000 == 0) && !seen[m.ID] {
				seen[m.ID] = true
				out = append(out, m.ID)
			}
		}
	}
	return out
}

// releaseCats maps a site category (id or description) to standard ids.
func (e *Engine) releaseCats(v string, byDesc bool) []int {
	var out []int
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		for _, m := range e.Def.Mappings() {
			if (byDesc && strings.EqualFold(m.Desc, part)) || (!byDesc && m.ID == part) {
				if id, ok := CategoryID(m.Cat); ok {
					out = appendUnique(out, id)
				}
			}
		}
	}
	return out
}

func appendUnique(s []int, v int) []int {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

// queryVars builds the template variables for a search.
func (e *Engine) queryVars(q newznab.Query) (map[string]any, error) {
	vars := e.baseVars()
	epString := ""
	if q.Type == "tvsearch" && q.Season != "" {
		switch {
		case len(q.Season) == 4 && strings.Contains(q.Ep, "/"):
			md := strings.SplitN(q.Ep, "/", 2)
			epString = q.Season + "." + md[0] + "." + md[1]
		case q.Ep != "":
			s, _ := strconv.Atoi(q.Season)
			ep, _ := strconv.Atoi(q.Ep)
			epString = fmt.Sprintf("S%02dE%02d", s, ep)
		default:
			s, _ := strconv.Atoi(q.Season)
			epString = fmt.Sprintf("S%02d", s)
		}
	}
	kw := strings.TrimSpace(strings.TrimSpace(q.Q) + " " + epString)
	if q.Type == "music" && q.Q == "" {
		kw = strings.TrimSpace(q.Artist + " " + q.Album)
	}
	var err error
	if kw, err = applyFilters(kw, e.Def.Search.KeywordsFilters, e.now(), vars); err != nil {
		return nil, err
	}
	imdb := strings.ToLower(q.IMDbID)
	if imdb != "" && !strings.HasPrefix(imdb, "tt") {
		imdb = "tt" + imdb
	}
	query := map[string]any{
		"Type": q.Type, "Q": q.Q, "Keywords": kw, "Series": q.Q, "Movie": q.Q, "Season": q.Season, "Ep": q.Ep,
		"Episode": epString, "IMDBID": imdb, "IMDBIDShort": strings.TrimPrefix(imdb, "tt"), "Artist": q.Artist, "Album": q.Album,
		"Limit": q.Limit, "Offset": q.Offset, "Extended": 1,
	}
	if q.Year > 0 {
		query["Year"] = q.Year
	}
	if q.TMDbID > 0 {
		query["TMDBID"] = q.TMDbID
	}
	if q.TVDbID > 0 {
		query["TVDBID"] = q.TVDbID
	}
	if imdb == "" {
		query["IMDBID"], query["IMDBIDShort"] = nil, nil
	}
	cats := e.siteCats(q.Categories)
	vars["Query"] = query
	vars["Keywords"] = kw
	vars["Categories"] = cats
	return vars, nil
}

// errNeedLogin means a search landed on the sign-in page.
var errNeedLogin = errors.New("signed out")

// Search runs a query, signing in first (and once more if the session
// has expired).
func (e *Engine) Search(ctx context.Context, q newznab.Query) ([]newznab.Release, error) {
	if err := e.EnsureLogin(ctx); err != nil {
		return nil, err
	}
	rels, err := e.search(ctx, q)
	if errors.Is(err, errNeedLogin) && e.Def.Login != nil {
		if e.Def.Login.Method == "cookie" {
			return nil, e.loginFailed("cookie")
		}
		if err := e.Relogin(ctx); err != nil {
			return nil, err
		}
		rels, err = e.search(ctx, q)
		if errors.Is(err, errNeedLogin) {
			return nil, e.loginFailed(e.Def.Login.Method)
		}
	}
	return rels, err
}

// pace gives the limiter the site's own gap between requests, the
// definition's requestDelay, so it holds for every request: searches,
// logins and downloads, not only the pages of one search (field notes item
// 132, R8-2).
func (e *Engine) pace() {
	if e.Limiter != nil && e.LimitKey != "" {
		e.Limiter.SetMinGap(e.LimitKey, time.Duration(e.Def.RequestDelay*float64(time.Second)))
	}
}

func (e *Engine) search(ctx context.Context, q newznab.Query) ([]newznab.Release, error) {
	vars, err := e.queryVars(q)
	if err != nil {
		return nil, err
	}
	siteCats, _ := vars["Categories"].([]string)
	var out []newznab.Release
	seen := map[string]bool{}
	for i, sp := range e.Def.paths() {
		if len(sp.Categories) > 0 && len(siteCats) > 0 && !overlaps(sp.Categories, siteCats) {
			continue
		}
		// The limiter keeps the site's pace when there is one (pace);
		// without one, wait here.
		if i > 0 && e.Def.RequestDelay > 0 && e.Limiter == nil {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(e.Def.RequestDelay * float64(time.Second))):
			}
		}
		rels, err := e.searchPath(ctx, sp, vars)
		if err != nil {
			return nil, err
		}
		for _, r := range rels {
			if !seen[r.GUID] {
				seen[r.GUID] = true
				out = append(out, r)
			}
		}
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

func overlaps(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

func (e *Engine) searchPath(ctx context.Context, sp SearchPath, vars map[string]any) ([]newznab.Release, error) {
	p, err := Render(sp.Path, pathVars(vars))
	if err != nil {
		return nil, err
	}
	target := e.resolve(p, nil)
	form := url.Values{}
	raw := ""
	addInputs := func(m OrderedMap) error {
		for _, kv := range m {
			v, err := Render(kv.Value, vars)
			if err != nil {
				return err
			}
			if kv.Key == "$raw" {
				raw += v
				continue
			}
			form.Set(kv.Key, v)
		}
		return nil
	}
	if sp.InheritInputs == nil || *sp.InheritInputs {
		if err := addInputs(e.Def.Search.Inputs); err != nil {
			return nil, err
		}
	}
	if err := addInputs(sp.Inputs); err != nil {
		return nil, err
	}
	method := strings.ToUpper(firstNonEmpty(sp.Method, http.MethodGet))
	if raw != "" && method == http.MethodGet {
		enc := form.Encode()
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		if enc != "" {
			target += sep + enc
			sep = "&"
		}
		target += sep + strings.TrimPrefix(raw, "&")
		form = nil
	}
	pg, err := e.request(ctx, method, target, form, e.Def.Search.Headers, vars)
	if err != nil {
		var se *httpx.StatusError
		if errors.As(err, &se) && (se.Code == 401 || se.Code == 403) && e.Def.Login != nil {
			return nil, errNeedLogin
		}
		return nil, err
	}
	if e.onLoginPage(pg) {
		return nil, errNeedLogin
	}
	if strings.EqualFold(sp.Response.Type, "json") {
		return e.parseJSON(pg, sp, vars)
	}
	return e.parseHTML(pg, vars)
}

func (e *Engine) parseHTML(pg *page, vars map[string]any) ([]newznab.Release, error) {
	doc := pg.doc()
	s := e.Def.Search
	for _, eb := range s.Error {
		sel, err := compileT(eb.Selector, vars)
		if err != nil {
			continue
		}
		if el := sel.First(doc); el != nil {
			msg := strings.TrimSpace(el.TextContent())
			if eb.Message != nil {
				if v, ok, _ := e.htmlValue(doc, *eb.Message, vars); ok {
					msg = v
				}
			}
			return nil, fmt.Errorf("the site said: %s", msg)
		}
	}
	if e.Def.Login != nil && e.Def.Login.Test != nil && e.Def.Login.Test.Selector != "" && e.Def.Login.Method != "cookie" {
		// A results page without the signed-in marker means the session expired.
		if t, err := Compile(e.Def.Login.Test.Selector); err == nil && t.First(doc) == nil {
			if lf := e.Def.Login; lf.Path != "" {
				if f := MustCompile("input[type=password]").First(doc); f != nil {
					return nil, errNeedLogin
				}
			}
		}
	}
	rowSel, err := compileT(s.Rows.Selector, vars)
	if err != nil {
		return nil, err
	}
	rows := rowSel.All(doc)
	if s.Rows.After > 0 {
		if s.Rows.After >= len(rows) {
			rows = nil
		} else {
			rows = rows[s.Rows.After:]
		}
	}
	var remove *Selector
	if s.Rows.Remove != "" {
		if remove, err = compileT(s.Rows.Remove, vars); err != nil {
			return nil, err
		}
	}
	var dateHeader *Selector
	if dh := s.Rows.DateHeaders; dh != nil && dh.Selector != "" {
		dateHeader, _ = compileT(dh.Selector, vars)
	}
	var out []newznab.Release
	for _, row := range rows {
		dateText := ""
		if dateHeader != nil {
			for prev := prevElement(row); prev != nil; prev = prevElement(prev) {
				if dateHeader.Matches(prev, nil) {
					v, ok, _ := e.htmlValue(prev, SelectorBlock{Filters: s.Rows.DateHeaders.Filters, Attribute: s.Rows.DateHeaders.Attribute}, vars)
					if ok {
						dateText = v
					}
					break
				}
			}
		}
		r := row
		if remove != nil {
			r = row.Clone()
			for _, x := range remove.All(r) {
				x.Remove()
			}
		}
		res := map[string]any{}
		ok := true
		for _, f := range s.Fields {
			fv := copyVars(vars)
			fv["Result"] = res
			v, found, err := e.htmlValue(r, f.SelectorBlock, fv)
			if err != nil || !found {
				if isOptional(f) {
					continue
				}
				ok = false
				break
			}
			res[f.Name] = v
		}
		if !ok {
			continue
		}
		if dateText != "" {
			if _, has := res["date"]; !has {
				res["date"] = dateText
			}
		}
		if rel, ok := e.release(res, pg.url); ok {
			out = append(out, rel)
		}
	}
	return out, nil
}

func isOptional(f Field) bool {
	return f.Optional || strings.HasSuffix(f.Name, "_optional")
}

func copyVars(v map[string]any) map[string]any {
	out := make(map[string]any, len(v)+1)
	for k, x := range v {
		out[k] = x
	}
	return out
}

// htmlValue reads one SelectorBlock relative to scope. found=false means
// the selector matched nothing and there's no default.
func (e *Engine) htmlValue(scope *Node, sb SelectorBlock, vars map[string]any) (string, bool, error) {
	var v string
	switch {
	case sb.Text != nil:
		r, err := Render(*sb.Text, vars)
		if err != nil {
			return "", false, err
		}
		v = r
	case len(sb.Case) > 0:
		matched := false
		for _, kv := range sb.Case {
			if kv.Key == "*" {
				v, matched = kv.Value, true
				break
			}
			s, err := compileT(kv.Key, vars)
			if err != nil {
				return "", false, err
			}
			if s.Matches(scope, nil) || s.First(scope) != nil {
				v, matched = kv.Value, true
				break
			}
		}
		if !matched {
			return e.fallback(sb, vars)
		}
	default:
		el := scope
		if sb.Selector != "" {
			s, err := compileT(sb.Selector, vars)
			if err != nil {
				return "", false, err
			}
			el = s.First(scope)
			if el == nil && s.Matches(scope, nil) {
				el = scope
			}
		}
		if el == nil {
			return e.fallback(sb, vars)
		}
		if sb.Remove != "" {
			rs, err := compileT(sb.Remove, vars)
			if err != nil {
				return "", false, err
			}
			el = el.Clone()
			for _, x := range rs.All(el) {
				x.Remove()
			}
		}
		if sb.Attribute != "" {
			a, ok := el.Attr(strings.ToLower(sb.Attribute))
			if !ok {
				return e.fallback(sb, vars)
			}
			v = a
		} else {
			v = strings.TrimSpace(el.TextContent())
		}
	}
	v, err := applyFilters(v, sb.Filters, e.now(), vars)
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(v), true, nil
}

func (e *Engine) fallback(sb SelectorBlock, vars map[string]any) (string, bool, error) {
	if sb.Default != nil {
		v, err := Render(*sb.Default, vars)
		return v, err == nil, err
	}
	return "", false, nil
}

func (e *Engine) parseJSON(pg *page, sp SearchPath, vars map[string]any) ([]newznab.Release, error) {
	trimmed := bytes.TrimSpace(pg.body)
	if len(trimmed) == 0 || (sp.Response.NoResultsMessage != "" && strings.Contains(string(trimmed), sp.Response.NoResultsMessage)) {
		return nil, nil
	}
	var root any
	if err := json.Unmarshal(trimmed, &root); err != nil {
		return nil, fmt.Errorf("the site's answer isn't JSON: %w", err)
	}
	s := e.Def.Search
	if c := s.Rows.Count; c != nil && c.Selector != "" {
		if n := ParseInt(jsonString(jsonGet(root, c.Selector, nil))); n == 0 {
			return nil, nil
		}
	}
	type row struct{ v, parent any }
	var rows []row
	for _, r := range jsonRows(root, jsonSel(s.Rows.Selector, vars)) {
		if !jsonHas(r, s.Rows.Selector, vars) {
			continue
		}
		if s.Rows.Attribute != "" {
			sub := jsonGet(r, s.Rows.Attribute, nil)
			arr, ok := sub.([]any)
			if !ok {
				if s.Rows.MissingAttributeEqualsNoResults {
					continue
				}
				continue
			}
			for _, x := range arr {
				rows = append(rows, row{x, r})
			}
			continue
		}
		rows = append(rows, row{r, nil})
	}
	var out []newznab.Release
	for _, rw := range rows {
		res := map[string]any{}
		ok := true
		for _, f := range s.Fields {
			fv := copyVars(vars)
			fv["Result"] = res
			v, found, err := e.jsonValue(rw.v, rw.parent, f.SelectorBlock, fv)
			if err != nil || !found {
				if isOptional(f) {
					continue
				}
				ok = false
				break
			}
			res[f.Name] = v
		}
		if !ok {
			continue
		}
		if rel, ok := e.release(res, pg.url); ok {
			out = append(out, rel)
		}
	}
	return out, nil
}

func (e *Engine) jsonValue(v, parent any, sb SelectorBlock, vars map[string]any) (string, bool, error) {
	var s string
	switch {
	case sb.Text != nil:
		r, err := Render(*sb.Text, vars)
		if err != nil {
			return "", false, err
		}
		s = r
	case len(sb.Case) > 0:
		got := jsonString(jsonGet(v, jsonSel(sb.Selector, vars), parent))
		matched := false
		for _, kv := range sb.Case {
			if kv.Key == got || kv.Key == "*" {
				s, matched = kv.Value, true
				break
			}
		}
		if !matched {
			return e.fallback(sb, vars)
		}
	default:
		x := jsonGet(v, jsonSel(sb.Selector, vars), parent)
		if x == nil {
			return e.fallback(sb, vars)
		}
		s = jsonString(x)
	}
	s, err := applyFilters(s, sb.Filters, e.now(), vars)
	if err != nil {
		return "", false, err
	}
	return strings.TrimSpace(s), true, nil
}

// release turns a row's fields into a release.
func (e *Engine) release(res map[string]any, pageURL *url.URL) (newznab.Release, bool) {
	get := func(k string) string { return strings.TrimSpace(toString(res[k])) }
	title := get("title")
	if title == "" {
		return newznab.Release{}, false
	}
	r := newznab.Release{Title: title, DownloadVol: 1, UploadVol: 1}
	r.InfoURL = e.resolve(firstNonEmpty(get("details"), get("comments")), pageURL)
	r.Link = e.resolve(get("download"), pageURL)
	if m := get("magnet"); m != "" {
		r.MagnetURL = m
	}
	if h := get("infohash"); h != "" {
		r.InfoHash = strings.ToLower(h)
		if r.MagnetURL == "" && r.Link == "" {
			r.MagnetURL = "magnet:?xt=urn:btih:" + r.InfoHash + "&dn=" + url.QueryEscape(title)
		}
	}
	if r.Link == "" && e.Def.Download != nil {
		r.Link = r.InfoURL // the download block finds the link on the details page
	}
	if r.Link == "" {
		r.Link = r.MagnetURL
	}
	if r.Link == "" {
		return newznab.Release{}, false
	}
	// As Jackett: the download link identifies a release (a details page can list several).
	r.GUID = firstNonEmpty(r.Link, r.MagnetURL, r.InfoURL)
	r.Size = ParseSize(get("size"))
	r.Grabs = ParseInt(get("grabs"))
	r.Seeders = ParseInt(get("seeders"))
	leech := ParseInt(get("leechers"))
	if p := get("peers"); p != "" {
		r.Peers = ParseInt(p)
	} else {
		r.Peers = r.Seeders + leech
	}
	if d := get("date"); d != "" {
		if t, ok := ParseDate(d, e.now()); ok {
			r.PublishDate = t.UTC()
		}
	}
	if r.PublishDate.IsZero() {
		r.PublishDate = e.now().UTC()
	}
	if c := get("category"); c != "" {
		r.Categories = e.releaseCats(c, false)
	}
	if c := get("categorydesc"); c != "" && len(r.Categories) == 0 {
		r.Categories = e.releaseCats(c, true)
	}
	if len(r.Categories) == 0 {
		for _, m := range e.Def.Mappings() {
			if id, ok := CategoryID(m.Cat); ok {
				r.Categories = []int{id}
				break
			}
		}
	}
	if im := firstNonEmpty(get("imdbid"), get("imdb")); im != "" {
		digits := strings.TrimPrefix(strings.ToLower(im), "tt")
		if n := ParseInt(digits); n > 0 {
			r.IMDbID = fmt.Sprintf("tt%07d", n)
		}
	}
	r.TMDbID = ParseInt(get("tmdbid"))
	r.TVDbID = ParseInt(get("tvdbid"))
	if v := get("downloadvolumefactor"); v != "" {
		r.DownloadVol, _ = strconv.ParseFloat(v, 64)
	}
	if v := get("uploadvolumefactor"); v != "" {
		r.UploadVol, _ = strconv.ParseFloat(v, 64)
	}
	if v := get("minimumratio"); v != "" {
		r.MinRatio, _ = strconv.ParseFloat(v, 64)
	}
	return r, true
}

// Test signs in and runs an empty search; it returns how many results the
// site listed.
func (e *Engine) Test(ctx context.Context) (int, error) {
	rels, err := e.Search(ctx, newznab.Query{Type: "search"})
	return len(rels), err
}

// Download fetches a release: magnets come back as magnet, files as data.
// Definitions with a download block read the real link from the details
// page first.
func (e *Engine) Download(ctx context.Context, link string) (data []byte, name, magnet string, err error) {
	if strings.HasPrefix(strings.ToLower(link), "magnet:") {
		return nil, "", link, nil
	}
	if err := e.EnsureLogin(ctx); err != nil {
		return nil, "", "", err
	}
	vars := e.baseVars()
	if d := e.Def.Download; d != nil && (len(d.Selectors) > 0 || d.InfoHash != nil) {
		if b := d.Before; b != nil && b.Path != "" {
			form := url.Values{}
			for _, kv := range b.Inputs {
				v, _ := Render(kv.Value, vars)
				form.Set(kv.Key, v)
			}
			if _, err := e.request(ctx, firstNonEmpty(b.Method, http.MethodGet), e.resolve(b.Path, nil), form, d.Headers, vars); err != nil {
				return nil, "", "", fmt.Errorf("before the download: %w", err)
			}
		}
		pg, err := e.request(ctx, http.MethodGet, link, nil, d.Headers, vars)
		if err != nil {
			return nil, "", "", err
		}
		if e.onLoginPage(pg) {
			return nil, "", "", e.loginFailed(e.Def.Login.Method)
		}
		doc := pg.doc()
		if ih := d.InfoHash; ih != nil {
			h, ok1, _ := e.htmlValue(doc, ih.Hash, vars)
			t, _, _ := e.htmlValue(doc, ih.Title, vars)
			if ok1 && h != "" {
				return nil, "", "magnet:?xt=urn:btih:" + strings.ToLower(h) + "&dn=" + url.QueryEscape(t), nil
			}
		}
		found := ""
		for _, sb := range d.Selectors {
			if sb.Attribute == "" && sb.Text == nil {
				sb.Attribute = "href"
			}
			v, ok, err := e.htmlValue(doc, sb, vars)
			if err == nil && ok && v != "" {
				found = e.resolve(v, pg.url)
				break
			}
		}
		if found == "" {
			return nil, "", "", fmt.Errorf("%s's release page has no download link; the site may have changed", e.Name)
		}
		if strings.HasPrefix(strings.ToLower(found), "magnet:") {
			return nil, "", found, nil
		}
		link = found
	}
	return e.fetchFile(ctx, link)
}

func (e *Engine) fetchFile(ctx context.Context, link string) ([]byte, string, string, error) {
	c := *e.http
	var magnet string
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if strings.HasPrefix(strings.ToLower(req.URL.String()), "magnet:") {
			magnet = req.URL.String()
			return http.ErrUseLastResponse
		}
		if len(via) > 5 {
			return errors.New("too many redirects")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, "", "", err
	}
	e.pace()
	resp, err := httpx.Do(&c, e.Limiter, e.LimitKey, req)
	if err != nil {
		if magnet != "" {
			return nil, "", magnet, nil
		}
		return nil, "", "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if loc := resp.Header.Get("Location"); strings.HasPrefix(strings.ToLower(loc), "magnet:") {
		return nil, "", loc, nil
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return nil, "", "", err
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") || bytes.HasPrefix(bytes.TrimSpace(bytes.ToLower(b)), []byte("<!doctype html")) {
		return nil, "", "", fmt.Errorf("%s sent a web page instead of the torrent; its sign-in may have expired", e.Name)
	}
	name := path.Base(resp.Request.URL.Path)
	if cd := resp.Header.Get("Content-Disposition"); strings.Contains(cd, "filename=") {
		name = strings.Trim(strings.SplitN(cd, "filename=", 2)[1], `"; `)
	}
	return b, name, "", nil
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}

// resetJar is a cookie jar that can be emptied in place, so a re-login
// never swaps the jar under a request another search is making.
type resetJar struct {
	mu sync.Mutex
	j  *cookiejar.Jar
}

func newResetJar() *resetJar {
	j, _ := cookiejar.New(nil)
	return &resetJar{j: j}
}

func (r *resetJar) SetCookies(u *url.URL, cs []*http.Cookie) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.j.SetCookies(u, cs)
}

func (r *resetJar) Cookies(u *url.URL) []*http.Cookie {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.j.Cookies(u)
}

func (r *resetJar) reset() {
	j, _ := cookiejar.New(nil)
	r.mu.Lock()
	r.j = j
	r.mu.Unlock()
}

// compileT compiles a selector that may hold a template, e.g.
// "tr{{ if .Config.freeleech }}:has(img.free){{ end }}".
func compileT(sel string, vars map[string]any) (*Selector, error) {
	if strings.Contains(sel, "{{") {
		r, err := Render(sel, vars)
		if err != nil {
			return nil, err
		}
		sel = r
	}
	return Compile(sel)
}

// pathVars URL-encodes the search values a path template inserts (as
// Jackett does for paths): keywords, query values and categories. The
// owner's settings (an API host, say) are left as they are.
func pathVars(vars map[string]any) map[string]any {
	out := copyVars(vars)
	enc := func(v any) any {
		if s, ok := v.(string); ok {
			return url.QueryEscape(s)
		}
		return v
	}
	out["Keywords"] = enc(vars["Keywords"])
	if q, ok := vars["Query"].(map[string]any); ok {
		qq := make(map[string]any, len(q))
		for k, v := range q {
			qq[k] = enc(v)
		}
		out["Query"] = qq
	}
	if cs, ok := vars["Categories"].([]string); ok {
		cc := make([]string, len(cs))
		for i, c := range cs {
			cc[i] = url.QueryEscape(c)
		}
		out["Categories"] = cc
	}
	return out
}

// jsonSel renders a JSON path that holds a template and drops a row
// filter (":has(key:contains(value))"); jsonHas applies the filter.
func jsonSel(sel string, vars map[string]any) string {
	if strings.Contains(sel, "{{") {
		if r, err := Render(sel, vars); err == nil {
			sel = r
		}
	}
	if i := strings.Index(sel, ":has("); i >= 0 {
		sel = sel[:i]
	}
	return sel
}

var hasContains = regexp.MustCompile(`:has\((\w+):contains\("?([^")]*)"?\)\)`)

// jsonHas reports whether a JSON row passes the rows selector's
// ":has(key:contains(value))" filters (e.g. The Pirate Bay's uploader).
func jsonHas(row any, sel string, vars map[string]any) bool {
	if strings.Contains(sel, "{{") {
		if r, err := Render(sel, vars); err == nil {
			sel = r
		}
	}
	for _, m := range hasContains.FindAllStringSubmatch(sel, -1) {
		if !strings.Contains(jsonString(jsonGet(row, m[1], nil)), m[2]) {
			return false
		}
	}
	return true
}
