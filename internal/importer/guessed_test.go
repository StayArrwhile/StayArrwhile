package importer

import "testing"

// TestSourceNamed: a download's quality is a guess only when none of its
// names (the file's, the release's, the grabbed one's) says its source, so
// the importer's upgrade check ranks a 2160p as the engine did.
func TestSourceNamed(t *testing.T) {
	for _, c := range []struct {
		names []string
		want  bool
	}{
		{[]string{"Northlight.2024.2160p.x265-GRP.mkv", "Northlight.2024.2160p.x265-GRP", "Northlight.2024.2160p.x265-GRP"}, false},
		{[]string{"Northlight.2024.2160p.WEB-DL.x265-GRP.mkv", "Northlight.2024.2160p.x265-GRP", ""}, true},
		{[]string{"abc123.mkv", "Northlight.2024.2160p.BluRay.x265-GRP", ""}, true},
		{[]string{"", "", ""}, false},
	} {
		if got := sourceNamed(false, c.names...); got != c.want {
			t.Errorf("%v: named %v, want %v", c.names, got, c.want)
		}
	}
}
