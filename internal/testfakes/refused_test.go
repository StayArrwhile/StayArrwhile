package testfakes_test

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestARefusedAddressIsNeverGivenOut: the port behind a refused address
// can't be taken by a server for the rest of the test, and a dial to it is
// refused. A server closed for its address fails this: its port is free
// again (v0.4.4 step 4: Sonarr's fake got the port Lidarr pointed at).
func TestARefusedAddressIsNeverGivenOut(t *testing.T) {
	addr := testfakes.RefusedAddr(t)
	if ln, err := net.Listen("tcp", addr); err == nil {
		_ = ln.Close()
		t.Fatalf("a server could listen at the refused address %s: its port wasn't held", addr)
	}
	c, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err == nil {
		_ = c.Close()
		t.Fatalf("something answered at the refused address %s", addr)
	}
	// Refused, in Linux's words and Windows' alike, while dialling.
	var op *net.OpError
	if !errors.As(err, &op) || op.Op != "dial" || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("dial %s = %v, want a refused dial", addr, err)
	}
	if u := testfakes.RefusedURL(t); !strings.HasPrefix(u, "http://127.0.0.1:") || u == "http://"+addr {
		t.Fatalf("RefusedURL = %q, want a second held address", u)
	}
}

// TestNoTestUsesAClosedServersAddress is the class (rule 8): no test
// closes a server or listener and then uses its address as one where
// nothing answers. Its port is free again once closed, and another server
// can be given it. Use testfakes.RefusedAddr or RefusedURL instead.
func TestNoTestUsesAClosedServersAddress(t *testing.T) {
	fset := token.NewFileSet()
	var bad []string
	for _, dir := range []string{"cmd", "internal", "tools"} {
		err := filepath.WalkDir(filepath.Join("..", "..", dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "node_modules" || d.Name() == "testdata" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			for _, decl := range f.Decls {
				if fd, ok := decl.(*ast.FuncDecl); ok && fd.Body != nil {
					for _, pos := range closedThenUsed(fd.Body) {
						bad = append(bad, filepath.ToSlash(fset.Position(pos).String()))
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Fatalf("a closed server's or listener's address used afterwards (its port can be given to another server; use testfakes.RefusedAddr):\n  %s", strings.Join(bad, "\n  "))
	}
}

// closedThenUsed finds, in one function, a server or listener closed in
// line (not deferred, not in a cleanup) whose address, or a value made
// from it, is used after the close. It returns the closes.
func closedThenUsed(body *ast.BlockStmt) []token.Pos {
	made := map[string]bool{}      // servers and listeners opened here
	derived := map[string]string{} // a name holding an address -> its server
	ast.Inspect(body, func(n ast.Node) bool {
		as, ok := n.(*ast.AssignStmt)
		if !ok || len(as.Rhs) == 0 {
			return true
		}
		if c, ok := as.Rhs[0].(*ast.CallExpr); ok && opens(c) {
			if id, ok := as.Lhs[0].(*ast.Ident); ok {
				made[id.Name] = true
			}
			return true
		}
		for i, r := range as.Rhs {
			if i >= len(as.Lhs) {
				break
			}
			if id, ok := as.Lhs[i].(*ast.Ident); ok {
				if srv := addressOf(r, made); srv != "" {
					derived[id.Name] = srv
				}
			}
		}
		return true
	})
	var out []token.Pos
	for _, cl := range inlineCloses(body, made) {
		used := false
		ast.Inspect(body, func(n ast.Node) bool {
			if used || n == nil || n.Pos() <= cl.at {
				return !used
			}
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if id, ok := x.X.(*ast.Ident); ok && id.Name == cl.srv && (x.Sel.Name == "URL" || x.Sel.Name == "Addr" || x.Sel.Name == "Listener") {
					used = true
				}
			case *ast.Ident:
				if derived[x.Name] == cl.srv {
					used = true
				}
			}
			return !used
		})
		if used {
			out = append(out, cl.at)
		}
	}
	return out
}

// opens: httptest.NewServer, NewTLSServer, NewUnstartedServer, net.Listen.
func opens(c *ast.CallExpr) bool {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return (pkg.Name == "httptest" && strings.HasPrefix(sel.Sel.Name, "New") && strings.HasSuffix(sel.Sel.Name, "Server")) ||
		(pkg.Name == "net" && (sel.Sel.Name == "Listen" || sel.Sel.Name == "ListenTCP"))
}

// addressOf names the server whose address e reads (srv.URL, l.Addr()),
// or "".
func addressOf(e ast.Expr, made map[string]bool) string {
	srv := ""
	ast.Inspect(e, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && (sel.Sel.Name == "URL" || sel.Sel.Name == "Addr") {
			if id, ok := sel.X.(*ast.Ident); ok && made[id.Name] {
				srv = id.Name
			}
		}
		return srv == ""
	})
	return srv
}

type closeAt struct {
	srv string
	at  token.Pos
}

// inlineCloses are srv.Close() calls made in line: not in a defer, a go
// statement or a function literal (a t.Cleanup).
func inlineCloses(body *ast.BlockStmt, made map[string]bool) []closeAt {
	var out []closeAt
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit, *ast.DeferStmt, *ast.GoStmt:
			return false
		case *ast.CallExpr:
			if sel, ok := x.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Close" && len(x.Args) == 0 {
				if id, ok := sel.X.(*ast.Ident); ok && made[id.Name] {
					out = append(out, closeAt{srv: id.Name, at: x.End()})
				}
			}
		}
		return true
	})
	return out
}
