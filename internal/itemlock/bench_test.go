package itemlock_test

import (
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
)

// BenchmarkATurn is a free turn taken and given back, the cost every Lock
// pays: with the re-entry guard, a goroutine id read from a 64-byte stack
// header and the caller's frames on top.
func BenchmarkATurn(b *testing.B) {
	var l itemlock.Locks
	for b.Loop() {
		l.Lock("film", 1)()
	}
}
