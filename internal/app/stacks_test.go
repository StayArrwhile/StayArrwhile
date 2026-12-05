package app_test

import (
	"fmt"
	"runtime"
	"strings"
)

// appStacks is the stacks of the goroutines in the app's own code, for a
// wait that timed out (item 168): a test that waited for an event that
// never came said only "timed out", and the stall it hit couldn't be
// found again under the stress harness. Now the failure shows what the app
// was doing: who held a title's turn, which job was stuck, which poll was
// waiting. Idle goroutines (the HTTP server's, the queue's sleeping
// workers) are left out; the dump is capped at maxLines.
func appStacks() string {
	const maxLines = 400
	buf := make([]byte, 8<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var keep []string
	lines, skipped := 0, 0
	for _, g := range strings.Split(string(buf), "\n\n") {
		if !strings.Contains(g, "stayarrwhile/internal/") || strings.Contains(g, "app_test.appStacks") {
			continue
		}
		n := strings.Count(g, "\n") + 1
		if lines+n > maxLines {
			skipped++
			continue
		}
		keep = append(keep, g)
		lines += n
	}
	out := fmt.Sprintf("goroutines in the app's code (%d shown", len(keep))
	if skipped > 0 {
		out += fmt.Sprintf(", %d more left out", skipped)
	}
	return out + "):\n" + strings.Join(keep, "\n\n")
}
