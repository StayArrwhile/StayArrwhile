package library

import (
	"testing"
	"time"
)

// TestSummariseSaysNoneHere (v0.3.3): an artist with nothing here yet reads
// "none here yet", never "no on disk"; with some, "two here".
func TestSummariseSaysNoneHere(t *testing.T) {
	for _, tc := range []struct {
		total, onDisk int
		want          string
	}{
		{6, 0, "Six albums, none here yet."},
		{6, 2, "Six albums, two here."},
		{1, 1, "One album, one here."},
	} {
		if got := summarise(tc.total, tc.onDisk, nil, true, time.UTC); got != tc.want {
			t.Errorf("summarise(%d, %d) = %q, want %q", tc.total, tc.onDisk, got, tc.want)
		}
	}
}
