package cardigann

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// Every definition in the bundled snapshot loads.
func TestBundledDefinitionsLoad(t *testing.T) {
	lib := Load(shipped(t), "")
	if len(lib.Problems) > 0 {
		byKind := map[string]int{}
		for _, p := range lib.Problems {
			k := p.Problem
			if i := strings.Index(k, ":"); i > 0 && i < 60 {
				k = k[:i]
			}
			byKind[k]++
		}
		var keys []string
		for k := range byKind {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			t.Logf("%4d × %s", byKind[k], k)
		}
		for i, p := range lib.Problems {
			if i < 40 {
				t.Logf("%s: %s", p.File, p.Problem)
			}
		}
		t.Errorf("%d of %d bundled definitions don't load", len(lib.Problems), len(lib.Problems)+len(lib.Defs))
	}
	if len(lib.Defs) < 500 {
		t.Errorf("only %d bundled definitions", len(lib.Defs))
	}
}

// Every regex the bundled definitions use compiles.
func TestBundledRegexesCompile(t *testing.T) {
	lib := Load(shipped(t), "")
	bad := 0
	check := func(id string, fs []Filter) {
		for _, f := range fs {
			switch strings.ToLower(f.Name) {
			case "regexp", "re_replace":
				if _, err := compileRegex(f.arg(0)); err != nil {
					bad++
					if bad <= 20 {
						t.Logf("%s: %v", id, err)
					}
				}
			}
		}
	}
	for _, d := range lib.List() {
		check(d.ID, d.Search.KeywordsFilters)
		check(d.ID, d.Search.Rows.Filters)
		for _, f := range d.Search.Fields {
			check(d.ID, f.Filters)
		}
	}
	if bad > 0 {
		t.Errorf("%d patterns don't compile", bad)
	}
}

// What a site needs, as the Add indexer picker says it (item 62): a
// browser challenge from StayArrwhile's own key or Prowlarr's
// info_flaresolverr note, and whether a browser's cookie can stand in for
// the sign-in (a cookie sign-in, or a captcha).
func TestDefinitionNeeds(t *testing.T) {
	lib := Load(shipped(t), filepath.Join(root, "definitions"))
	for _, c := range []struct {
		id          string
		flare, cook bool
	}{
		{"ext-to", true, false},     // own key
		{"1337x", true, false},      // info_flaresolverr
		{"eztv", true, false},       // info_flaresolverr
		{"yts", false, false},       // public, no challenge
		{"pier", false, true},       // signs in with a cookie
		{"lockkeeper", false, true}, // captcha at sign-in
		{"marina", false, false},    // username and password
		{"thepiratebay", false, false},
	} {
		d, ok := lib.Get(c.id)
		if !ok {
			t.Fatalf("%s isn't loaded", c.id)
		}
		if d.NeedsFlareSolverr() != c.flare || d.TakesCookie() != c.cook {
			t.Errorf("%s: NeedsFlareSolverr %v, TakesCookie %v; want %v, %v", c.id, d.NeedsFlareSolverr(), d.TakesCookie(), c.flare, c.cook)
		}
	}
}
