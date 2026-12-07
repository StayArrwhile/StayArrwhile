package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/stayarrwhile/stayarrwhile/internal/users"
)

// The permission matrix (F35 stage 2, item 5): every operation in
// openapi.yaml says who may call it (x-access), and this test calls each one
// as every kind of caller and checks the answer against that row. A new
// operation without x-access fails it, so nobody adds a route without
// saying who it is for.
//
// x-access is one of:
//
//	public       anyone, signed in or not
//	user         anyone signed in, or the API key
//	person       anyone signed in as themselves (not the API key, which is no one's account)
//	page:a,b     the owner, admins and the API key, and a member or kids account allowed one of the pages
//	page:byKind  the same, for the page of the kind asked for (film, series or music)
//	admin        the owner, admins and the API key
//	adminPerson  the owner and admins, signed in as themselves (not the API key)
//	owner        the owner, signed in as themselves
//
// and a page level can add ";perm:<permission>", which a member or kids
// account needs as well. A refused caller gets 401 when signed out and 403
// otherwise. An allowed one gets anything else: the test sends ids that
// don't exist and a body that can't be read (an array where an object is
// due, an object where an array is), so a 404 or a 400 is the handler past
// its access check, and an allowed call changes nothing. A public operation
// may answer 401 or 403 for its own reasons (a sign-in that failed, or a
// sign-in method that's off); it is refused only by "Please sign in".

// matrixCaller is one kind of caller.
type matrixCaller struct {
	name     string
	c        *client
	role     string   // "" signed out
	pages    []string // a member or kids account's pages
	perms    []string // and its permissions
	apiKey   bool
	signedIn bool
}

// matrixOp is one operation from openapi.yaml.
type matrixOp struct {
	id, method, path, access string
	query                    string
	body                     string // "" when it takes none
	kindPage                 string // the page of the kind asked for
	// tmpl is the path as openapi.yaml writes it ("/films/{id}"), and params
	// its path and query parameters (fitwalk_test.go fills them in).
	tmpl   string
	params []matrixParam
}

// matrixParam is one of an operation's path or query parameters.
type matrixParam struct {
	name, in string
	required bool
	enum     []string
	sample   string // what the matrix sends
}

// skipWhenAllowed are operations whose allowed call would undo the test's
// own callers or wait for ever; only their refusals are checked.
var skipWhenAllowed = map[string]string{
	"logout":           "signs the caller out",
	"regenerateApiKey": "replaces the API key the test calls with",
	"streamEvents":     "a stream that stays open",
	"restartServer":    "restarts the server",
}

// outsideLibrary narrows a page level for a title that isn't in the library
// (the test's ids never are): the title page's gates (item 159 A-5) open
// any title to Discover, and a library title to its library page too.
var outsideLibrary = map[string]string{
	"getTitle":             users.PageDiscover,
	"getPlayLinksForTitle": users.PageDiscover,
}

func TestEveryOperationSaysWhoMayCallIt(t *testing.T) {
	ops := matrixOps(t)
	var missing, bad []string
	for _, op := range ops {
		switch {
		case op.access == "":
			missing = append(missing, op.method+" "+op.path+" ("+op.id+")")
		case !validAccess(op.access):
			bad = append(bad, op.id+": "+op.access)
		}
	}
	if len(missing) > 0 {
		t.Errorf("%d operations in openapi.yaml have no x-access (who may call them):\n  %s", len(missing), strings.Join(missing, "\n  "))
	}
	if len(bad) > 0 {
		t.Errorf("unknown x-access values:\n  %s", strings.Join(bad, "\n  "))
	}
}

func validAccess(a string) bool {
	switch a {
	case "public", "user", "person", "admin", "adminPerson", "owner":
		return true
	}
	page, perm, hasPerm := strings.Cut(a, ";perm:")
	if hasPerm && !slices.Contains(users.AllPerms, perm) {
		return false
	}
	pages, ok := strings.CutPrefix(page, "page:")
	if !ok || pages == "" {
		return false
	}
	if pages == "byKind" {
		return true
	}
	for _, p := range strings.Split(pages, ",") {
		if users.PageLabels[p] == "" {
			return false
		}
	}
	return true
}

func TestPermissionMatrix(t *testing.T) {
	t.Parallel()
	ops := matrixOps(t)
	w := newFilmWorld(t, nil, nil)
	callers := matrixCallers(t, w)
	type cell struct {
		status int
		title  string
	}
	got := map[string]map[string]cell{}
	var wrong []string
	for _, op := range ops {
		got[op.id] = map[string]cell{}
		for _, cl := range callers {
			want := allowedFor(op, cl)
			// Without a row, an allowed call can't be told from a refused one, so
			// those with side effects are left to the row being written.
			if skipWhenAllowed[op.id] != "" && (want || (op.access == "" && cl.signedIn)) {
				continue
			}
			status, title := matrixCall(t, cl, op)
			got[op.id][cl.name] = cell{status, title}
			if op.access == "" {
				continue // TestEveryOperationSaysWhoMayCallIt reports it
			}
			refused := status == http.StatusUnauthorized || status == http.StatusForbidden
			if op.access == "public" {
				refused = status == http.StatusUnauthorized && title == "Please sign in"
			}
			switch {
			case want && refused:
				wrong = append(wrong, fmt.Sprintf("%s %s (%s, x-access %s) as %s: %d %q, want it allowed", op.method, op.path, op.id, op.access, cl.name, status, title))
			case !want && !cl.signedIn && status != http.StatusUnauthorized:
				wrong = append(wrong, fmt.Sprintf("%s %s (%s, x-access %s) signed out: %d %q, want 401", op.method, op.path, op.id, op.access, status, title))
			case !want && cl.signedIn && status != http.StatusForbidden:
				wrong = append(wrong, fmt.Sprintf("%s %s (%s, x-access %s) as %s: %d %q, want 403", op.method, op.path, op.id, op.access, cl.name, status, title))
			}
		}
	}
	if dump := os.Getenv("PERMMATRIX_DUMP"); dump != "" {
		var b strings.Builder
		names := make([]string, len(callers))
		for i, cl := range callers {
			names[i] = cl.name
		}
		fmt.Fprintf(&b, "op\tmethod path\tx-access\t%s\n", strings.Join(names, "\t"))
		for _, op := range ops {
			fmt.Fprintf(&b, "%s\t%s %s\t%s", op.id, op.method, op.path, op.access)
			for _, n := range names {
				c, ok := got[op.id][n]
				if !ok {
					b.WriteString("\t-")
					continue
				}
				fmt.Fprintf(&b, "\t%d %s", c.status, c.title)
			}
			b.WriteString("\n")
		}
		if err := os.WriteFile(dump, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(wrong)
	if len(wrong) > 0 {
		t.Errorf("%d answers differ from openapi.yaml's x-access:\n  %s", len(wrong), strings.Join(wrong, "\n  "))
	}
}

// allowedFor says whether op's x-access lets the caller in.
func allowedFor(op matrixOp, cl matrixCaller) bool {
	admin := cl.role == "owner" || cl.role == "admin"
	switch op.access {
	case "public":
		return true
	case "user":
		return cl.signedIn
	case "person":
		return cl.signedIn && !cl.apiKey
	case "admin":
		return admin
	case "adminPerson":
		return admin && !cl.apiKey
	case "owner":
		return cl.role == "owner" && !cl.apiKey
	}
	page, perm, hasPerm := strings.Cut(op.access, ";perm:")
	pages, ok := strings.CutPrefix(page, "page:")
	if !ok {
		return false
	}
	if admin {
		return true
	}
	if !cl.signedIn || (hasPerm && !slices.Contains(cl.perms, perm)) {
		return false
	}
	if pages == "byKind" {
		pages = op.kindPage
	}
	if narrow, ok := outsideLibrary[op.id]; ok {
		pages = narrow
	}
	for _, p := range strings.Split(pages, ",") {
		if slices.Contains(cl.pages, p) {
			return true
		}
	}
	return false
}

// matrixCallers signs in one of each kind of caller: signed out; a kids
// account and a member allowed every page; a member who may also decide
// others' requests; a member for each single page; an admin; the API key;
// and the owner.
func matrixCallers(t *testing.T, w *filmWorld) []matrixCaller {
	t.Helper()
	var secret struct{ Key string }
	expect(t, w.c.do("POST", "/api/v1/settings/apikey/reveal", nil, &secret), http.StatusOK)
	key := w.h.client()
	key.key = secret.Key
	person := func(name, role string, pages, perms []string) matrixCaller {
		t.Helper()
		var u map[string]any
		username := strings.ToLower(strings.ReplaceAll(name, " ", ""))
		pass := "a long local password " + username
		expect(t, w.c.do("POST", "/api/v1/users", map[string]any{"displayName": name, "username": username, "email": username + "@home.lan",
			"role": role, "password": pass}, &u), http.StatusCreated)
		if role != "admin" {
			expect(t, w.c.do("PATCH", "/api/v1/users/"+jsonNum(u["id"].(float64)), map[string]any{"pages": pages, "permissions": perms}, nil), http.StatusOK)
		}
		c := w.h.client()
		expect(t, c.do("POST", "/api/v1/auth/login", map[string]any{"username": username, "password": pass}, nil), http.StatusOK)
		return matrixCaller{name: name, c: c, role: role, pages: pages, perms: perms, signedIn: true}
	}
	member := users.DefaultPerms(users.RoleMember)
	out := []matrixCaller{
		{name: "signed out", c: w.h.client()},
		person("Kid All", "kids", users.AllPages, users.DefaultPerms(users.RoleKids)),
		person("Member All", "member", users.AllPages, member),
		person("Manager", "member", users.AllPages, append(slices.Clone(member), users.PermManage)),
	}
	for _, pg := range users.AllPages {
		out = append(out, person("Member "+pg, "member", []string{pg}, member))
	}
	return append(out,
		person("Admin", "admin", nil, nil),
		matrixCaller{name: "API key", c: key, role: "admin", apiKey: true, signedIn: true},
		matrixCaller{name: "owner", c: w.c, role: "owner", signedIn: true},
	)
}

// matrixCall calls op as cl with ids that don't exist, the required query
// parameters, and a body that can't be read when it takes one. It returns
// the status and the problem's title.
func matrixCall(t *testing.T, cl matrixCaller, op matrixOp) (int, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	target := cl.c.h.srv.URL + "/api/v1" + op.path
	if op.query != "" {
		target += "?" + op.query
	}
	var rd io.Reader
	if op.body != "" {
		rd = bytes.NewReader([]byte(op.body))
	}
	req, err := http.NewRequestWithContext(ctx, op.method, target, rd)
	if err != nil {
		t.Fatal(err)
	}
	if op.body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if op.method != http.MethodGet {
		req.Header.Set("Origin", cl.c.h.srv.URL)
	}
	if cl.c.key != "" {
		req.Header.Set("X-Api-Key", cl.c.key)
	}
	// The caller keeps its cookies whatever the answer says: a failed sign-in
	// (login is public, so every caller calls it) clears the session cookie.
	hc := &http.Client{Jar: keepJar{cl.c.http.Jar}, CheckRedirect: cl.c.http.CheckRedirect}
	resp, err := hc.Do(req)
	if err != nil {
		t.Fatalf("%s %s as %s: %v", op.method, op.path, cl.name, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var p struct {
		Title string `json:"title"`
	}
	_ = json.Unmarshal(b, &p)
	return resp.StatusCode, p.Title
}

// matrixOps reads every operation from openapi.yaml, with its x-access and
// placeholder path and query values.
func matrixOps(t *testing.T) []matrixOp {
	t.Helper()
	raw, err := os.ReadFile("../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var spec map[string]any
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	comps, _ := spec["components"].(map[string]any)
	resolve := func(m map[string]any) map[string]any {
		for range 5 {
			ref, ok := m["$ref"].(string)
			if !ok {
				return m
			}
			parts := strings.Split(strings.TrimPrefix(ref, "#/components/"), "/")
			if len(parts) != 2 {
				t.Fatalf("unexpected $ref %s", ref)
			}
			group, _ := comps[parts[0]].(map[string]any)
			next, ok := group[parts[1]].(map[string]any)
			if !ok {
				t.Fatalf("unresolved $ref %s", ref)
			}
			m = next
		}
		return m
	}
	sample := func(name string, schema map[string]any) string {
		schema = resolve(schema)
		if enum, ok := schema["enum"].([]any); ok && len(enum) > 0 {
			return fmt.Sprint(enum[0])
		}
		switch schema["type"] {
		case "integer", "number":
			return "999999"
		case "boolean":
			return "true"
		case "array":
			if items, ok := schema["items"].(map[string]any); ok {
				return sampleItem(resolve(items))
			}
		}
		if name == "name" {
			return "no-such-file.zip"
		}
		return "x"
	}
	paths, _ := spec["paths"].(map[string]any)
	var ops []matrixOp
	for p, item := range paths {
		pi, _ := item.(map[string]any)
		shared, _ := pi["parameters"].([]any)
		for _, method := range []string{"get", "put", "post", "patch", "delete"} {
			o, ok := pi[method].(map[string]any)
			if !ok {
				continue
			}
			op := matrixOp{method: strings.ToUpper(method), path: p, tmpl: p}
			op.id, _ = o["operationId"].(string)
			op.access, _ = o["x-access"].(string)
			op.body = unreadableBody(resolve, o)
			params, _ := o["parameters"].([]any)
			var query []string
			for _, pr := range append(append([]any{}, shared...), params...) {
				pm, _ := pr.(map[string]any)
				pm = resolve(pm)
				name, _ := pm["name"].(string)
				schema, _ := pm["schema"].(map[string]any)
				in, _ := pm["in"].(string)
				required, _ := pm["required"].(bool)
				mp := matrixParam{name: name, in: in, required: required, sample: sample(name, schema)}
				if enum, ok := resolve(schema)["enum"].([]any); ok {
					for _, e := range enum {
						mp.enum = append(mp.enum, fmt.Sprint(e))
					}
				}
				op.params = append(op.params, mp)
				switch pm["in"] {
				case "path":
					op.path = strings.ReplaceAll(op.path, "{"+name+"}", sample(name, schema))
				case "query":
					if req, _ := pm["required"].(bool); req {
						query = append(query, name+"="+sample(name, schema))
					}
				}
				if name == "kind" {
					op.kindPage = map[string]string{"film": users.PageFilms, "series": users.PageSeries, "music": users.PageMusic}[sample(name, schema)]
				}
			}
			op.query = strings.Join(query, "&")
			ops = append(ops, op)
		}
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].path+ops[i].method < ops[j].path+ops[j].method })
	if len(ops) < 250 {
		t.Fatalf("read %d operations from openapi.yaml; the reader missed some", len(ops))
	}
	return ops
}

// unreadableBody is a JSON body the operation can't decode: an array where
// it takes an object, an object where it takes an array; "" when it takes
// no body.
func unreadableBody(resolve func(map[string]any) map[string]any, o map[string]any) string {
	rb, ok := o["requestBody"].(map[string]any)
	if !ok {
		return ""
	}
	rb = resolve(rb)
	content, _ := rb["content"].(map[string]any)
	if j, ok := content["application/json"].(map[string]any); ok {
		if schema, ok := j["schema"].(map[string]any); ok && resolve(schema)["type"] == "array" {
			return "{}"
		}
	}
	return "[]"
}

// keepJar sends a jar's cookies and takes none back.
type keepJar struct{ http.CookieJar }

func (keepJar) SetCookies(*url.URL, []*http.Cookie) {}

func sampleItem(schema map[string]any) string {
	if enum, ok := schema["enum"].([]any); ok && len(enum) > 0 {
		return fmt.Sprint(enum[0])
	}
	if schema["type"] == "integer" {
		return "999999"
	}
	return "x"
}
