package fsx

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The class: a rename that replaces whatever is at its destination. Every
// rename or move of a library file, or of a file in a folder the owner
// chose, goes through RenameNoReplace. os.Rename (and the raw system calls
// behind it) may appear only where replacing is the point, in the app's own
// folders, each with its reason here. A new one fails this test until it
// uses RenameNoReplace or is added below with why.
var renameAllowed = map[string]string{
	"internal/backup/restore.go": "the restore swaps the app's own database and key in its config folder at start-up, " +
		"before anything else runs; the live files go aside first, with an undo",
	"internal/logging/logging.go": "rotating the app's own log files, where replacing the oldest is the point",
	"internal/metadata/coverart/coverart.go": "the app's own cover cache in its config folder: a fresh download " +
		"replaces the cached copy on purpose",
	"internal/metadata/images/images.go": "the app's own artwork cache in its config folder: a fresh download " +
		"replaces the cached copy on purpose",
	"internal/testfakes/testfakes.go": "the fake download clients, inside tests' temporary folders",
	"cmd/stayarrwhile/faketools.go":   "installs the fake ffprobe, ffmpeg and alass for development into a tools folder",
}

// renameCalls are the functions that rename with replace.
var renameCalls = map[string]bool{"os.Rename": true, "syscall.Rename": true, "unix.Rename": true, "unix.Renameat": true,
	"windows.MoveFile": true, "windows.MoveFileEx": true, "syscall.MoveFile": true}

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
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				pkg, ok := sel.X.(*ast.Ident)
				if !ok || !renameCalls[pkg.Name+"."+sel.Sel.Name] {
					return true
				}
				seen[rel] = true
				if _, ok := renameAllowed[rel]; !ok {
					found = append(found, rel+": "+pkg.Name+"."+sel.Sel.Name)
				}
				return true
			})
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
	for file := range renameAllowed {
		if !seen[file] {
			t.Errorf("%s no longer renames with replace: take it off renameAllowed", file)
		}
	}
}
