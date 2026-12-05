package cardigann

import (
	"fmt"
	"strings"
	"sync"
	"text/template"
	"time"

	"github.com/dlclark/regexp2"
)

// Cardigann templates are Go text/template (Cardigann began as a Go
// project), with two helper functions definitions rely on: join and
// re_replace. Missing values render as "".

var tmplCache sync.Map // string → *template.Template

var funcs = template.FuncMap{
	"join": func(v any, sep string) string {
		switch x := v.(type) {
		case []string:
			return strings.Join(x, sep)
		case []any:
			parts := make([]string, len(x))
			for i, e := range x {
				parts[i] = fmt.Sprint(e)
			}
			return strings.Join(parts, sep)
		case nil:
			return ""
		}
		return fmt.Sprint(v)
	},
	"re_replace": func(s any, pattern, repl string) (string, error) {
		re, err := compileRegex(pattern)
		if err != nil {
			return "", err
		}
		return re.Replace(toString(s), repl, -1, -1)
	},
}

func toString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

// Render executes a template string against vars.
func Render(src string, vars map[string]any) (string, error) {
	if !strings.Contains(src, "{{") {
		return src, nil
	}
	var t *template.Template
	if v, ok := tmplCache.Load(src); ok {
		t = v.(*template.Template)
	} else {
		var err error
		t, err = template.New("t").Funcs(funcs).Option("missingkey=zero").Parse(src)
		if err != nil {
			return "", fmt.Errorf("template %q: %w", src, err)
		}
		tmplCache.Store(src, t)
	}
	var b strings.Builder
	if err := t.Execute(&b, vars); err != nil {
		return "", fmt.Errorf("template %q: %w", src, err)
	}
	return strings.ReplaceAll(b.String(), "<no value>", ""), nil
}

var reCache sync.Map

// compileRegex compiles a .NET-flavoured pattern (definitions are written
// for .NET's regex engine) with a match timeout, so a bad pattern can't
// hang a search.
func compileRegex(p string) (*regexp2.Regexp, error) {
	if v, ok := reCache.Load(p); ok {
		return v.(*regexp2.Regexp), nil
	}
	re, err := regexp2.Compile(dotnetPattern(p), regexp2.None)
	if err != nil {
		return nil, fmt.Errorf("pattern %q: %w", p, err)
	}
	re.MatchTimeout = 250 * time.Millisecond
	reCache.Store(p, re)
	return re, nil
}
