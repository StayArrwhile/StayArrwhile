// Command icons copies the app's icons from the brand files (docs/brand, the
// sofa on its wave, F28) into web/public: the SVG favicon, the 32 and 16 px
// PNG favicons, the Apple touch icon and the PWA icons, maskable included.
// The SVG favicon is the hand-cut 16 px silhouette: browsers draw it in a
// 16 px tab, where the full drawing's lines blur.
// The brand SVGs are the source: change them, run `node docs/brand/render.cjs`,
// then this: go run ./tools/icons
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// files maps each web/public file to its brand source.
var files = []struct{ dst, src string }{
	{"favicon.svg", "stayarrwhile-icon-16.svg"},
	{"icons/favicon-32.png", "stayarrwhile-icon-32.png"},
	{"icons/favicon-16.png", "stayarrwhile-icon-16.png"},
	{"icons/apple-touch-icon.png", "stayarrwhile-icon-180.png"},
	{"icons/icon-192.png", "stayarrwhile-icon-192.png"},
	{"icons/icon-512.png", "stayarrwhile-icon-512.png"},
	{"icons/icon-maskable-512.png", "stayarrwhile-icon-maskable-512.png"},
}

func copyIcons(brand, public string) error {
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(brand, f.src)) //nolint:gosec // a fixed table of brand files
		if err != nil {
			return fmt.Errorf("read %s: %w", f.src, err)
		}
		dst := filepath.Join(public, filepath.FromSlash(f.dst))
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
			return fmt.Errorf("make %s: %w", filepath.Dir(dst), err)
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil { //nolint:gosec // public web assets
			return fmt.Errorf("write %s: %w", f.dst, err)
		}
		fmt.Printf("%-30s ← docs/brand/%s\n", f.dst, f.src)
	}
	return nil
}

func main() {
	if err := copyIcons(filepath.Join("docs", "brand"), filepath.Join("web", "public")); err != nil {
		fmt.Fprintln(os.Stderr, "icons:", err)
		os.Exit(1)
	}
}
