package cardigann

import (
	"strings"
	"testing"
	"time"
)

const doc = `<html><body>
<div id="main" class="wrap big">
 <table class="t"><tr class="h"><th>a</th></tr>
  <tr class="r odd"><td>1</td><td><a href="/x?id=1" data-k="Alpha">One <b>bold</b></a></td></tr>
  <tr class="r"><td>2</td><td><a href="magnet:?xt=2">Two</a></td></tr>
  <tr class="r odd"><td>3</td><td><span>none</span></td></tr>
 </table>
 <ul><li>first<li>second<li class="last">third</ul>
 <p>para one<p>para two
 <img src="a.png"><br/><input name="x" value="&amp;y" disabled>
</div><script>if (a < b) { "</div>" }</script></body></html>`

func texts(ns []*Node) string {
	var out []string
	for _, n := range ns {
		out = append(out, strings.TrimSpace(n.TextContent()))
	}
	return strings.Join(out, "|")
}

func TestSelectors(t *testing.T) {
	root := ParseHTML(doc)
	cases := []struct{ sel, want string }{
		{"table > tbody > tr.r", "1One bold|2Two|3none"}, // the inserted tbody
		{"tr.r:nth-child(2)", "1One bold"},
		{"tr:nth-child(odd)", "a|2Two"},
		{"tr:nth-child(2n+3)", "2Two"},
		{"tr.r:last-child", "3none"},
		{"tr:has(a[href^=magnet])", "2Two"},
		{"tr.r:not(.odd)", "2Two"},
		{"tr:has(> td > span)", "3none"},
		{"td:contains('Two')", "Two"},
		{"a[data-k=alpha i]", "One bold"},
		{"a[href*='id=1']", "One bold"},
		{"a[href$='xt=2']", "Two"},
		{"li", "first|second|third"},
		{"li + li", "second|third"},
		{"li:first-child ~ li.last", "third"},
		{"#main.wrap.big > p", "para one|para two"},
		{"div p:nth-of-type(2)", "para two"},
		{"td:eq(0)", "1|2|3"},
		{"*[name]", ""},
		{"tr.h th, li.last", "a|third"},
	}
	for _, c := range cases {
		s, err := Compile(c.sel)
		if err != nil {
			t.Errorf("%s: %v", c.sel, err)
			continue
		}
		if got := texts(s.All(root)); got != c.want {
			t.Errorf("%s = %q, want %q", c.sel, got, c.want)
		}
	}
	in := MustCompile("input").First(root)
	if v, _ := in.Attr("value"); v != "&y" {
		t.Errorf("entity in attribute: %q", v)
	}
	if MustCompile("script").First(root).TextContent() != `if (a < b) { "</div>" }` {
		t.Error("script is raw text")
	}
	for _, bad := range []string{"tr:hover", "a[", "a::", "td:nth-child(x)"} {
		if _, err := Compile(bad); err == nil {
			t.Errorf("%s compiled", bad)
		}
	}
}

func TestFieldSelectorsLikeQuerySelector(t *testing.T) {
	root := ParseHTML(`<div class="a"><b>outside</b><div class="row"><b>x</b><span><i>y</i></span></div></div>`)
	row := MustCompile("div.row").First(root)
	// As in a browser, ancestors outside the row may match; results stay inside it.
	if got := texts(MustCompile("div.a b").All(row)); got != "x" {
		t.Errorf("div.a b from the row = %q", got)
	}
	if got := texts(MustCompile(":scope > span > i").All(row)); got != "y" {
		t.Errorf(":scope > span > i = %q", got)
	}
	if MustCompile(":scope > i").First(row) != nil {
		t.Error(":scope > i matched a grandchild")
	}
	if got := texts(MustCompile("b:not(.z)b").All(row)); got != "x" {
		t.Errorf("repeated type = %q", got)
	}
}

func TestFilters(t *testing.T) {
	now := time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC)
	cases := []struct {
		in   string
		f    Filter
		want string
	}{
		{"/dl.php?id=5&x=1", Filter{Name: "querystring", Args: "id"}, "5"},
		{"Size: 1.4 GB", Filter{Name: "regexp", Args: `([\d.]+ GB)`}, "1.4 GB"},
		{"S02E04", Filter{Name: "re_replace", Args: []any{`S0?(\d+)E(\d+)`, "$1x$2"}}, "2x04"},
		{"a-b-c", Filter{Name: "split", Args: []any{"-", -1}}, "c"},
		{"  x ", Filter{Name: "trim"}, "x"},
		{"x", Filter{Name: "prepend", Args: "y"}, "yx"},
		{"Ünïcødé", Filter{Name: "diacritics", Args: "replace"}, "Unicøde"},
		{"a%20b", Filter{Name: "urldecode"}, "a b"},
		{"3 hours ago", Filter{Name: "timeago"}, "2026-11-20T07:58:00Z"},
		{"1 day, 2 hours", Filter{Name: "timeago"}, "2026-11-19T08:58:00Z"},
		{"yesterday 23:10", Filter{Name: "fuzzytime"}, "2026-11-19T23:10:00Z"},
		{"17/11/2026 08:05", Filter{Name: "dateparse", Args: "dd/MM/yyyy HH:mm"}, "2026-11-17T08:05:00Z"},
		{"Nov 3 2026", Filter{Name: "dateparse", Args: "Jan 2 2006"}, "2026-11-03T00:00:00Z"},
		{`{"a":[{"n":"x"},{"n":"y"}]}`, Filter{Name: "jsonjoinarray", Args: []any{"a", ","}}, `{"n":"x"},{"n":"y"}`},
		{"1080p, x265, junk", Filter{Name: "validate", Args: "1080p,x265"}, "1080p,x265"},
	}
	for _, c := range cases {
		got, err := applyFilter(c.in, c.f, now, nil)
		if err != nil || got != c.want {
			t.Errorf("%s(%q) = %q, %v; want %q", c.f.Name, c.in, got, err, c.want)
		}
	}
	if _, err := applyFilter("x", Filter{Name: "nope"}, now, nil); err == nil {
		t.Error("unknown filter accepted")
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{
		"1.5 GB": 1610612736, "700 MiB": 734003200, "1,234.5 MB": 1294467072, "1,5 GB": 1610612736,
		"2.1 Go": 2254857830, "512": 512, "12 KB": 12288, "1.2T": 1319413953331, "n/a": 0,
		// A cell with more in it after the unit: 1337x's seeders, in a span.
		"1.5 GB29": 1610612736, "1.5 GB 29": 1610612736, "700 MiB1137": 734003200,
		// A no-break space (or another kind of space) before the unit.
		"1.5 GB": 1610612736, "700 MiB": 734003200, "1.5 GB29": 1610612736,
		"1.5 GBytes": 1610612736, "2 bytes": 2,
		// Thousands grouped by spaces or dots, with a decimal comma.
		"1 234,5 MB": 1294467072, "1 234,5 MB": 1294467072, "1.234,5 MB": 1294467072, "1,234 MB": 1293942784,
		"12 345 678": 12345678, "3 GB": 3221225472,
		// No number with a unit, and not a number alone: unknown.
		"3 files": 0, "1080p": 0, "x265": 0, "2024-11-20": 0, "3.0": 0, "": 0,
	} {
		if got := ParseSize(in); got != want {
			t.Errorf("ParseSize(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestTemplates(t *testing.T) {
	vars := map[string]any{"Keywords": "a b", "Config": map[string]any{"s": "x", "on": nil}, "Categories": []string{"1", "2"},
		"Query": map[string]any{"Season": ""}}
	for src, want := range map[string]string{
		"{{ .Keywords }}": "a b",
		"{{ if .Config.on }}yes{{ else }}no{{ end }}":   "no",
		"{{ join .Categories \",\" }}":                  "1,2",
		"{{ range .Categories }}&c={{ . }}{{ end }}":    "&c=1&c=2",
		"{{ re_replace .Keywords \" \" \"+\" }}":        "a+b",
		"{{ .Missing }}{{ .Query.Nope }}":               "",
		"{{ if or .Query.Season .Keywords }}k{{ end }}": "k",
		"{{ if eq .Config.s \"x\" }}match{{ end }}":     "match",
	} {
		got, err := Render(src, vars)
		if err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", src, got, err, want)
		}
	}
}

func TestGoLayout(t *testing.T) {
	for in, want := range map[string]string{
		"yyyy-MM-dd HH:mm:ss":    "2006-01-02 15:04:05",
		"dddd d MMMM yyyy":       "Monday 2 January 2006",
		"MMM d yyyy, HH:mm":      "Jan 2 2006, 15:04",
		"dd.MM.yy 'at' hh:mm tt": "02.01.06 at 03:04 PM",
		"2006-01-02":             "2006-01-02",
	} {
		if got := goLayout(in); got != want {
			t.Errorf("goLayout(%q) = %q, want %q", in, got, want)
		}
	}
}
