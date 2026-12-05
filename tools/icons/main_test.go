package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// TestIconsMatchTheBrand (F6): every icon the web app serves is a copy of
// its brand file, so the favicon and the PWA icons never drift from
// docs/brand. If it fails, run: go run ./tools/icons
func TestIconsMatchTheBrand(t *testing.T) {
	brand := filepath.Join("..", "..", "docs", "brand")
	public := filepath.Join("..", "..", "web", "public")
	for _, f := range files {
		want, err := os.ReadFile(filepath.Join(brand, f.src))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(filepath.Join(public, filepath.FromSlash(f.dst)))
		if err != nil {
			t.Fatalf("%s: %v (run go run ./tools/icons)", f.dst, err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("web/public/%s differs from docs/brand/%s: run go run ./tools/icons", f.dst, f.src)
		}
	}
}

func TestCopyIcons(t *testing.T) {
	brand, public := t.TempDir(), t.TempDir()
	for i, f := range files {
		if err := os.WriteFile(filepath.Join(brand, f.src), []byte{byte(i), 'x'}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := copyIcons(brand, public); err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		b, err := os.ReadFile(filepath.Join(public, filepath.FromSlash(f.dst)))
		if err != nil || !bytes.Equal(b, []byte{byte(i), 'x'}) {
			t.Fatalf("%s: %v %v", f.dst, err, b)
		}
	}
}
