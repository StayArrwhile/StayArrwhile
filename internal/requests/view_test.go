package requests

import (
	"strings"
	"testing"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// TestFoundWordsUseTheHarbour (v0.3.3): a request's "what happens next"
// says where its download stands as the flight card does, and names no
// indexer or release, since the person who asked reads it too.
func TestFoundWordsUseTheHarbour(t *testing.T) {
	for _, tc := range []struct {
		status   string
		progress float64
		want     string
	}{
		{"queued", 0, "Found. Waiting for a download slot."},
		{"downloading", 0.62, "Found. At sea, 62% done."},
		{"paused", 0.3, "Found. At sea, paused at 30%."},
		{"completed", 1, "Found and downloaded. Unloading: the files are being moved."},
		{"importing", 1, "Found and downloaded. Unloading: the files are being moved."},
		{"blocked", 1, "Found and downloaded. Delayed: the import needs a look."},
	} {
		t.Run(tc.status, func(t *testing.T) {
			got := foundWords(dbgen.Download{Status: tc.status, Progress: tc.progress, Indexer: "Lighthouse", Title: "Wren.2025.1080p.WEB-DL-NTb"})
			if got != tc.want {
				t.Fatalf("foundWords(%s) = %q, want %q", tc.status, got, tc.want)
			}
			for _, w := range []string{"Lighthouse", "Wren", "ownloading", "mporting", "talled"} {
				if strings.Contains(got, w) {
					t.Fatalf("foundWords(%s) = %q says %q", tc.status, got, w)
				}
			}
		})
	}
}
