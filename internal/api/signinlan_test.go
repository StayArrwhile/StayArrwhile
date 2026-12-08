package api

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// requireSignInOnLan is kept for API clients that send it, and never read:
// StayArrwhile never skips sign-in by network, so no address, forwarded or
// not, lets anyone in without signing in. Outside the setting itself and
// its copy to and from the API, nothing in the server or the web app may
// name it.
func TestNothingReadsRequireSignInOnLan(t *testing.T) {
	t.Parallel()
	allowed := map[string]bool{
		"internal/settings/settings.go":     true, // the field and its default
		"internal/api/handlers_settings.go": true, // copied to and from the API as it is
		"web/src/api/schema.d.ts":           true, // generated
	}
	root := filepath.Join("..", "..")
	var found []string
	for _, dir := range []string{"internal", filepath.Join("web", "src")} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				if name == "gen" || name == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			ext := filepath.Ext(name)
			if strings.HasSuffix(name, "_test.go") || (ext != ".go" && ext != ".ts" && ext != ".tsx") {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			b, err := os.ReadFile(p) //nolint:gosec // the repository's own files
			if err != nil {
				return err
			}
			if strings.Contains(strings.ToLower(string(b)), "requiresigninonlan") && !allowed[rel] {
				found = append(found, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(found) > 0 {
		t.Errorf("requireSignInOnLan is read in %v: it means nothing, and sign-in must never be skipped by network", found)
	}
}
