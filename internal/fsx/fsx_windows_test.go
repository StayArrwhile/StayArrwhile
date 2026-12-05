//go:build windows

package fsx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Paths past Windows' old 260-character limit get the extended-length
// form, `\\?\` (or `\\?\UNC\` for a share); short ones and ones already in
// that form pass through.
func TestLongPath(t *testing.T) {
	long := strings.Repeat("Northlight Extended Edition ", 10) // 280 characters
	for _, c := range []struct{ in, want string }{
		{`C:\media\films\Northlight (2024)\Northlight.mkv`, `C:\media\films\Northlight (2024)\Northlight.mkv`},
		{`C:\media\` + long + `\a.mkv`, `\\?\C:\media\` + long + `\a.mkv`},
		{`\\nas\share\Media\` + long + `\a.mkv`, `\\?\UNC\nas\share\Media\` + long + `\a.mkv`},
		{`\\?\C:\media\` + long + `\a.mkv`, `\\?\C:\media\` + long + `\a.mkv`},
		{`\\?\UNC\nas\share\Media\` + long + `\a.mkv`, `\\?\UNC\nas\share\Media\` + long + `\a.mkv`},
	} {
		if got := longPath(c.in); got != c.want {
			t.Errorf("longPath(%q)\n = %q\nwant %q", c.in, got, c.want)
		}
	}
}

// A move with a path past 260 characters works.
func TestALongPathMoves(t *testing.T) {
	dir := t.TempDir()
	deep := filepath.Join(dir, strings.Repeat("a", 100), strings.Repeat("b", 100), strings.Repeat("c", 40))
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Skipf("this filesystem won't make a long path: %v", err)
	}
	from, to := filepath.Join(deep, "from.flac"), filepath.Join(deep, "to.flac")
	if err := os.WriteFile(from, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if len(to) < 260 {
		t.Fatalf("the path is only %d characters", len(to))
	}
	if err := noReplace(from, to); err != nil {
		t.Fatalf("the platform's no-replace move of a long path: %v", err)
	}
	if _, err := os.Stat(to); err != nil {
		t.Fatal(err)
	}
}
