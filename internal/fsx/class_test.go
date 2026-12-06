package fsx

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// The class: a rename that replaces whatever is at its destination. Every
// rename or move of a library file, or of a file in a folder the owner
// chose, goes through RenameNoReplace. os.Rename (and the system calls
// behind it) may appear only where replacing is the point, in the app's own
// folders: each function here, with its reason. A new one, anywhere else
// (another function in the same file too), fails this test until it uses
// RenameNoReplace or is added below with why.
var renameAllowed = map[string]string{
	"internal/backup/restore.go:Stage": "stages a verified restore in the app's own config folder " +
		"(restore-pending), cleared first",
	"internal/backup/restore.go:ApplyPending": "the restore swaps the app's own database and key in its config " +
		"folder at start-up, before anything else runs; the live files go aside first, with an undo",
	"internal/logging/logging.go:(RollingFile).rotate": "rotating the app's own log files, where replacing the oldest is the point",
	"internal/metadata/coverart/coverart.go:(Cache).fetch": "the app's own cover cache in its config folder: a fresh " +
		"download replaces the cached copy on purpose",
	"internal/metadata/images/images.go:(Cache).fetch": "the app's own artwork cache in its config folder: a fresh " +
		"download replaces the cached copy on purpose",
	"internal/testfakes/testfakes.go:(QBit).move": "the fake download client, inside tests' temporary folders",
	"cmd/stayarrwhile/faketools.go:copyFile":      "installs the fake ffprobe, ffmpeg and alass for development into a tools folder",
}

// renameCalls are the functions that rename with replace, by the import
// path of their package (whatever name a file gives it).
var renameCalls = map[string]map[string]bool{
	"os":                       {"Rename": true},
	"syscall":                  {"Rename": true, "Renameat": true, "MoveFile": true},
	"golang.org/x/sys/unix":    {"Rename": true, "Renameat": true, "Renameat2": true},
	"golang.org/x/sys/windows": {"Rename": true, "MoveFile": true, "MoveFileEx": true},
}

// noReplaceForm says whether a call is the no-replace form of a call that
// can be either: renameat2 with RENAME_NOREPLACE, MoveFileEx with flags 0.
func noReplaceForm(fn string, call *ast.CallExpr) bool {
	if call == nil || len(call.Args) == 0 {
		return false
	}
	flags := call.Args[len(call.Args)-1]
	switch fn {
	case "Renameat2":
		named := false
		ast.Inspect(flags, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == "RENAME_NOREPLACE" {
				named = true
			}
			return true
		})
		return named
	case "MoveFileEx":
		lit, ok := flags.(*ast.BasicLit)
		return ok && lit.Value == "0"
	}
	return false
}

// replaceRenames lists a file's renames that replace, each as
// "file:function: pkg.Func".
func replaceRenames(rel string, f *ast.File) []string {
	names := map[string]string{} // the name a file uses → import path
	var found []string
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		if renameCalls[p] == nil {
			continue
		}
		name := path.Base(p)
		if imp.Name != nil {
			name = imp.Name.Name
		}
		if name == "." {
			found = append(found, rel+": a dot import of "+p+" hides its renames")
		}
		names[name] = p
	}
	for _, d := range f.Decls {
		where := rel + ":" + declName(d)
		calls := map[*ast.SelectorExpr]*ast.CallExpr{}
		ast.Inspect(d, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if sel, ok := c.Fun.(*ast.SelectorExpr); ok {
					calls[sel] = c
				}
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok || pkg.Obj != nil { // a local variable, not a package
				return true
			}
			p, ok := names[pkg.Name]
			if !ok || !renameCalls[p][sel.Sel.Name] || noReplaceForm(sel.Sel.Name, calls[sel]) {
				return true
			}
			found = append(found, where+": "+p+"."+sel.Sel.Name)
			return true
		})
	}
	return found
}

// declName is a declaration's function, as "Func" or "(Type).Method", or
// "var" for a package-level declaration.
func declName(d ast.Decl) string {
	fd, ok := d.(*ast.FuncDecl)
	if !ok {
		return "var"
	}
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	t := fd.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if ix, ok := t.(*ast.IndexExpr); ok {
		t = ix.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return "(" + id.Name + ")." + fd.Name.Name
	}
	return fd.Name.Name
}

func TestEveryRenameOfALibraryFileRefusesToReplace(t *testing.T) {
	root := filepath.Join("..", "..")
	var found []string
	seen := map[string]bool{}
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "gen" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(rel, "internal/fsx/") {
				return nil // the helper itself
			}
			f, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
			if err != nil {
				return err
			}
			for _, r := range replaceRenames(rel, f) {
				where := r[:strings.LastIndex(r, ": ")]
				seen[where] = true
				if _, ok := renameAllowed[where]; !ok {
					found = append(found, r)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	sort.Strings(found)
	for _, f := range found {
		t.Errorf("%s replaces what is at its destination: use fsx.RenameNoReplace, or allow it in renameAllowed with the reason", f)
	}
	for where := range renameAllowed {
		if !seen[where] {
			t.Errorf("%s no longer renames with replace: take it off renameAllowed", where)
		}
	}
}

// The scan itself: a rename that replaces is found under any name its
// package is imported as, through each system call, and in the function
// it is in, so another function in an allowed file is caught.
func TestTheRenameScanFindsEveryForm(t *testing.T) {
	src := `package x

import (
	xos "os"
	"syscall"
	"golang.org/x/sys/unix"
	win "golang.org/x/sys/windows"
)

type Cache struct{}

func (c *Cache) fetch() { _ = xos.Rename("a", "b") }
func later() { _ = syscall.Renameat(0, "a", 0, "b") }
func plain() { _ = unix.Renameat2(0, "a", 0, "b", 0) }
func safe() { _ = unix.Renameat2(0, "a", 0, "b", unix.RENAME_NOREPLACE) }
func move() { _ = win.MoveFileEx(nil, nil, win.MOVEFILE_REPLACE_EXISTING) }
func keep() { _ = win.MoveFileEx(nil, nil, 0) }
func local() { xos := struct{ Rename func() }{}; xos.Rename() }

var hook = syscall.Rename
`
	f, err := parser.ParseFile(token.NewFileSet(), "x.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(replaceRenames("x.go", f), "\n")
	want := strings.Join([]string{
		"x.go:(Cache).fetch: os.Rename",
		"x.go:later: syscall.Renameat",
		"x.go:plain: golang.org/x/sys/unix.Renameat2",
		"x.go:move: golang.org/x/sys/windows.MoveFileEx",
		"x.go:var: syscall.Rename",
	}, "\n")
	if got != want {
		t.Errorf("found:\n%s\nwant:\n%s", got, want)
	}
}
