package quality

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestWords reads the table web/src/lib/qualityWords.test.ts reads too, so
// the server and the interface say a quality the same way.
func TestWords(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "quality-words.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Name, Words string }
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := Words(c.Name); got != c.Words {
			t.Errorf("Words(%q) = %q, want %q", c.Name, got, c.Words)
		}
	}
	// Every known quality has words of its own, never its raw name.
	seen := map[string]bool{}
	for _, c := range cases {
		seen[c.Name] = true
	}
	for _, q := range All {
		if !seen[q.Name] {
			t.Errorf("%s is missing from testdata/quality-words.json", q.Name)
		}
	}
}
