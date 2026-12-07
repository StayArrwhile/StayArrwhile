package cardigann

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/newznab"
)

// World-In-HD's pages give no size, and its definition fills one in from a
// case table by category: "5GB" for every 1080p film, "20GB" for anything
// in 2160p. The table's values were read as real sizes, so a 60 GB 2160p
// release was judged as 20 GB and passed a size rule it breaks. A size from
// a case table is the definition's own, never the page's: unknown.
func TestACaseTableSizeIsAStandIn(t *testing.T) {
	const page = `<html><body>
<div class="torrent-item">
  <div class="category">Films 2160p</div>
  <a class="torrentlink" href="/torrent/aaa" title="Northlight 2024 2160p UHD BluRay x265-GRP"><img class="img-responsive" src="/p.jpg"></a>
  <div class="download-item"><a href="/download/aaa">get</a></div>
  <div class="seeders">12</div><div class="leechers">1</div><div class="completed">3</div>
</div>
<div class="torrent-item">
  <div class="category">Films 1080p</div>
  <a class="torrentlink" href="/torrent/bbb" title="Northlight 2024 1080p BluRay x264-GRP"><img class="img-responsive" src="/p.jpg"></a>
  <div class="download-item"><a href="/download/bbb">get</a></div>
  <div class="seeders">30</div><div class="leechers">2</div><div class="completed">9</div>
</div>
</body></html>`
	const signedIn = `<html><body><form id="login-form" action="login" method="post"><input name="_username"><input name="_password"></form>
<a href="/logout">logout</a></body></html>`
	var rec recorder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if strings.HasPrefix(r.URL.Path, "/torrent/ajaxfiltertorrent/") {
			_, _ = w.Write([]byte(page))
			return
		}
		_, _ = w.Write([]byte(signedIn))
	}))
	t.Cleanup(srv.Close)
	d := bundledDef(t, "wihd")
	d.RequestDelay = 0
	e := New(d, "World-In-HD", srv.URL, map[string]string{"username": "someone", "password": "invented"}, &http.Client{Timeout: 5 * time.Second})
	e.Now = func() time.Time { return fixtureNow }
	rels, err := e.Search(context.Background(), newznab.Query{Type: "movie", Q: "Northlight 2024", Categories: []int{2000}})
	if err != nil {
		t.Fatalf("search: %v (asked %v)", err, rec.list())
	}
	if len(rels) != 2 {
		t.Fatalf("%d releases read from the page (asked %v): %+v", len(rels), rec.list(), rels)
	}
	for _, r := range rels {
		if r.Size != 0 || !r.SizeStandIn || r.SizeText == "" {
			t.Errorf("%q: %d bytes from the definition's own table (%q), stand-in %v; want unknown", r.Title, r.Size, r.SizeText, r.SizeStandIn)
		}
	}
}

// Every shipped definition's size field, read the way the engine reads it
// with no page at all: its text (filtered) and its default, rendered with
// no results or with what the fields it reads give with no page, and each
// value of a case table (filtered). Whatever of those reads as a size is
// the definition's own, and must come out unknown. A new definition, or a
// new shape of an old one, can't bring a made-up size in unseen.
func TestNoShippedDefinitionMakesUpASize(t *testing.T) {
	lib := Load(shipped(t), "")
	ids := make([]string, 0, len(lib.Defs))
	for id := range lib.Defs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	shapes := map[string][]string{}
	for _, id := range ids {
		d := lib.Defs[id]
		e := New(d, id, "http://192.0.2.1/", nil, &http.Client{Timeout: time.Second})
		e.Now = func() time.Time { return fixtureNow }
		for _, f := range d.Search.Fields {
			if f.Name != "size" {
				continue
			}
			for _, shape := range sizeShapes(f.SelectorBlock, d.Search.Fields) {
				shapes[shape] = append(shapes[shape], id)
			}
			for _, v := range withoutAPage(t, e, d.Search.Fields, f, 1) {
				if ParseSize(v) == 0 {
					continue
				}
				if size, _, standIn := e.pageSize(v); size != 0 || !standIn {
					t.Errorf("%s: its size field gives %q with no page at all, read as %d bytes (stand-in %v); want unknown", id, v, size, standIn)
				}
			}
		}
	}
	for _, s := range []string{"text", "default", "case", "reads another field"} {
		t.Logf("size fields that can give a size of their own by %s: %d (%s)", s, len(shapes[s]), strings.Join(shapes[s], ", "))
	}
	if got := shapes["case"]; len(got) != 1 || got[0] != "wihd" {
		t.Errorf("size fields with a case table: %v (want wihd's, the one when this was written: look at each new one)", got)
	}
}

// sizeShapes names how a size field can give a size without the page.
func sizeShapes(sb SelectorBlock, fields Fields) []string {
	var out []string
	if sb.Text != nil {
		out = append(out, "text")
	}
	if sb.Default != nil {
		out = append(out, "default")
	}
	if len(sb.Case) > 0 {
		out = append(out, "case")
	}
	for _, g := range fields {
		if g.Name != "size" && (sb.Text != nil && strings.Contains(*sb.Text, ".Result."+g.Name) ||
			sb.Default != nil && strings.Contains(*sb.Default, ".Result."+g.Name)) {
			out = append(out, "reads another field")
			break
		}
	}
	return out
}

// withoutAPage is what field f gives with no page, as htmlValue and
// jsonValue read it, following the fields it reads depth deep. It is the
// test's own reading, not standIns'.
func withoutAPage(t *testing.T, e *Engine, fields Fields, f Field, depth int) []string {
	t.Helper()
	results := []map[string]any{{}}
	if depth > 0 {
		for _, g := range fields {
			if g.Name == f.Name {
				continue
			}
			if (f.Text == nil || !strings.Contains(*f.Text, ".Result."+g.Name)) && (f.Default == nil || !strings.Contains(*f.Default, ".Result."+g.Name)) {
				continue
			}
			for _, v := range withoutAPage(t, e, fields, g, depth-1) {
				results = append(results, map[string]any{g.Name: v})
			}
		}
	}
	var out []string
	add := func(v string, filter bool, vars map[string]any) {
		if filter {
			var err error
			if v, err = applyFilters(v, f.Filters, fixtureNow, vars); err != nil {
				return
			}
		}
		out = append(out, strings.TrimSpace(v))
	}
	for _, r := range results {
		vars := e.baseVars()
		vars["Result"] = r
		if f.Text != nil {
			if v, err := Render(*f.Text, vars); err == nil {
				add(v, true, vars)
			}
		}
		if f.Default != nil {
			if v, err := Render(*f.Default, vars); err == nil {
				add(v, false, vars)
			}
		}
	}
	vars := e.baseVars()
	vars["Result"] = map[string]any{}
	for _, kv := range f.Case {
		add(kv.Value, true, vars)
	}
	return out
}
