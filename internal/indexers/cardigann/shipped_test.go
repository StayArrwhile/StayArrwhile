package cardigann

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shippedSource is the checkout's indexer-definitions folder: the
// Prowlarr/Indexers snapshot, which ships beside the program, under its own
// licence, rather than built into it.
var shippedSource = filepath.Join("..", "..", "..", "indexer-definitions")

// shipped copies the shipped definitions to a folder of their own, as the
// image holds them, and returns it: the engine reads whatever folder it is
// given, never the checkout's by itself.
func shipped(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	entries, err := os.ReadDir(shippedSource)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(shippedSource, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dst, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dst
}

// The definitions from Prowlarr/Indexers (by way of Jackett, GPL-2.0) ship
// as their own files, with their own licence and notice, apart from the
// program (GPL-3.0). Without them, Load says so in plain words, and
// StayArrwhile's own definitions (built in) still load.
func TestShippedDefinitionsStandApart(t *testing.T) {
	t.Parallel()
	lic, err := os.ReadFile(filepath.Join(shippedSource, "LICENSE"))
	if err != nil || !strings.Contains(string(lic), "GNU GENERAL PUBLIC LICENSE") || !strings.Contains(string(lic), "Version 2, June 1991") {
		t.Errorf("the shipped folder's LICENSE isn't the GPL-2.0 (%v)", err)
	}
	notice, err := os.ReadFile(filepath.Join(shippedSource, "NOTICE.md"))
	for _, want := range []string{"https://github.com/Prowlarr/Indexers", "https://github.com/Jackett/Jackett", "GPL-2.0", "3c0b044b0b6b03e36c51dfe87b454e62a5d681a0"} {
		if err != nil || !strings.Contains(string(notice), want) {
			t.Errorf("the shipped folder's NOTICE.md doesn't name %s (%v)", want, err)
		}
	}
	entries, _ := own.ReadDir("own")
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".yml") {
			if _, err := os.Stat(filepath.Join(shippedSource, e.Name())); err == nil {
				t.Errorf("%s is StayArrwhile's own and also in the shipped folder", e.Name())
			}
		}
	}

	lib := Load(shipped(t), "")
	if lib.Missing != "" || len(lib.Defs) < 500 {
		t.Fatalf("from a copy of the shipped folder: %d definitions, missing %q", len(lib.Defs), lib.Missing)
	}
	for name, dir := range map[string]string{"no folder": filepath.Join(t.TempDir(), "gone"), "an empty folder": t.TempDir()} {
		lib := Load(dir, "")
		if lib.Missing != MissingWords(dir) || len(lib.Problems) != 1 || lib.Problems[0].File != dir {
			t.Errorf("%s: missing %q, problems %+v", name, lib.Missing, lib.Problems)
		}
		if _, ok := lib.Get("ext-to"); !ok || len(lib.Defs) != 1 {
			t.Errorf("%s: %d definitions, want StayArrwhile's own one (ext-to)", name, len(lib.Defs))
		}
		if !strings.Contains(lib.Missing, "pull it again") || !strings.Contains(lib.Missing, "STAYARR_INDEXER_DEFINITIONS") {
			t.Errorf("%s: %q doesn't say what to do", name, lib.Missing)
		}
	}
}
