package system

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestCheckFolder(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	ok := CheckFolder(dir)
	if !ok.Exists || !ok.Writable || ok.Problem != "" || ok.TotalBytes == 0 {
		t.Fatalf("temp dir check = %+v", ok)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("write test left files behind: %v", entries)
	}
	if c := CheckFolder(filepath.Join(dir, "missing")); c.Exists || c.Problem == "" {
		t.Fatalf("missing = %+v", c)
	}
	if c := CheckFolder(file); c.Exists || c.Problem == "" {
		t.Fatalf("file = %+v", c)
	}
	if c := CheckFolder("relative/path"); c.Problem == "" {
		t.Fatalf("relative = %+v", c)
	}
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{512: "512 B", 2048: "2.0 KB", 186 << 20: "186.0 MB"} {
		if got := formatBytes(n); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", n, got, want)
		}
	}
}

// The owner's NAS share refused "/media/.recycle" with ENOENT although
// /media was writable (field notes item 11): the message says why in plain
// words and suggests the same folder without the dot.
func TestRecycleBinProblemExplainsDotFolders(t *testing.T) {
	err := &os.PathError{Op: "mkdir", Path: "/media/.recycle", Err: syscall.ENOENT}
	msg := recycleProblem("/media/.recycle", err)
	for _, want := range []string{"couldn't create /media/.recycle", "start with a dot", "/media/_recycle"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
	if msg := CheckRecycleBin(filepath.Join(t.TempDir(), "_recycle")); msg != "" {
		t.Fatalf("a writable bin reports %q", msg)
	}
}
