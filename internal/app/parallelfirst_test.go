package app_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"testing"
)

// TestParallelComesFirst reads this package's tests: a test (or subtest)
// that calls t.Parallel() calls it before anything else, before its world
// is built.
//
// Go parks a parallel test at t.Parallel() until every serial test in the
// package has finished. A test that built its world first kept that app
// running the whole time it was parked (its download poller every 40 ms,
// the heartbeat, the job queue), all of them on SQLite, whose allocations
// share one lock in modernc's libc. A dozen parked apps per process slowed
// every other test several times over on a four-core CI runner, until
// their waits ran out.
func TestParallelComesFirst(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 50 {
		t.Fatalf("found %d test files; run from the package's folder", len(files))
	}
	var bad []string
	fset := token.NewFileSet()
	for _, p := range files {
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			var body *ast.BlockStmt
			var typ *ast.FuncType
			switch fn := n.(type) {
			case *ast.FuncDecl:
				body, typ = fn.Body, fn.Type
			case *ast.FuncLit:
				body, typ = fn.Body, fn.Type
			}
			name := testingT(typ)
			if body == nil || name == "" {
				return true
			}
			for i, s := range body.List {
				if i > 0 && callsParallel(s, name) {
					bad = append(bad, fset.Position(s.Pos()).String())
				}
			}
			return true
		})
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Errorf("%s: t.Parallel() isn't the first statement: call it first, so the test's app isn't running while the test waits its turn", b)
	}
}

// testingT is the name of a function's one *testing.T parameter, or "".
func testingT(ft *ast.FuncType) string {
	if ft == nil || ft.Params == nil || len(ft.Params.List) != 1 || len(ft.Params.List[0].Names) != 1 {
		return ""
	}
	star, ok := ft.Params.List[0].Type.(*ast.StarExpr)
	if !ok {
		return ""
	}
	sel, ok := star.X.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "T" {
		return ""
	}
	if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "testing" {
		return ""
	}
	return ft.Params.List[0].Names[0].Name
}

// callsParallel says whether s is name.Parallel().
func callsParallel(s ast.Stmt, name string) bool {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := es.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Parallel" {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == name
}
