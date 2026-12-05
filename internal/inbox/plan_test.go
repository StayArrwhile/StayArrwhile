package inbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A plan that can't be filed as it is says why: a file already at a
// destination (any file: nothing is ever filed over another), two files
// for one name, or a path outside the music folder or the inbox.
func TestAPlanSaysWhyItCantBeFiled(t *testing.T) {
	root := filepath.Join(t.TempDir(), "music")
	inbox := filepath.Join(root, "_inbox")
	lib := Library{Root: root, Inbox: inbox}
	taken := filepath.Join(root, "Harbour", "Low Tide (2021)", "01 - Shore Road.flac")
	if err := os.MkdirAll(filepath.Dir(taken), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(taken, []byte("someone else's"), 0o644); err != nil {
		t.Fatal(err)
	}
	in := func(n string) string { return filepath.Join(inbox, "Low Tide", n) }
	to := func(n string) string { return filepath.Join(root, "Harbour", "Low Tide (2021)", n) }
	for _, c := range []struct {
		name  string
		moves []Move
		want  string
	}{
		{"fine", []Move{{From: in("1.flac"), To: to("01 - A.flac")}, {From: in("2.flac"), To: to("02 - B.flac")}}, ""},
		{"a file in the way", []Move{{From: in("1.flac"), To: taken}}, "A file is already at"},
		{"two for one name", []Move{{From: in("1.flac"), To: to("01 - A.flac")}, {From: in("2.flac"), To: to("01 - A.FLAC")}}, "would both be named"},
		{"outside the music folder", []Move{{From: in("1.flac"), To: filepath.Join(root, "..", "elsewhere", "1.flac")}}, "outside the music folder"},
		{"into the inbox", []Move{{From: in("1.flac"), To: filepath.Join(inbox, "x.flac")}}, "outside the music folder"},
		{"not from the inbox", []Move{{From: filepath.Join(root, "Other", "1.flac"), To: to("01 - A.flac")}}, "isn't in the inbox"},
		{"nothing to file", nil, "nothing to file"},
	} {
		got := strings.Join(check(lib, Plan{Moves: c.moves}), " ")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
