package itemlock_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
)

// The order check (order.go): a goroutine holding a turn that waits for
// another out of order is recorded; in order, one at a time, or by
// TryLock (which never waits) isn't.
func TestTheOrderCheck(t *testing.T) {
	found := itemlock.CheckOrder()
	before := len(found())
	var l itemlock.Locks
	ctx := context.Background()

	// In order: an artist's albums by id, as a move takes them.
	a1 := l.Lock("album", 1)
	a2 := l.Lock("album", 2)
	a2()
	a1()
	// One at a time.
	l.Lock("album", 9)()
	l.Lock("album", 3)()
	// TryLock never waits.
	a5 := l.Lock("album", 5)
	if u, ok := l.TryLock("album", 4); ok {
		u()
	}
	if got := found()[before:]; len(got) != 0 {
		t.Fatalf("recorded what was in order: %v", got)
	}
	// Out of order: holding album 5, waiting for album 4.
	if u, ok := l.LockWithin(ctx, "album", 4, time.Second); ok {
		u()
	}
	a5()
	got := found()[before:]
	if len(got) != 1 || !strings.Contains(got[0], "holding album:5 waited for album:4") || !strings.Contains(got[0], "order_test.go") {
		t.Fatalf("out of order: %v", got)
	}
	// Given back from another goroutine, a turn is forgotten.
	f1 := l.Lock("film", 7)
	done := make(chan struct{})
	go func() { f1(); close(done) }()
	<-done
	l.Lock("film", 6)()
	if n := len(found()) - before; n != 1 {
		t.Fatalf("a turn given back elsewhere still counted: %v", found()[before:])
	}
	// Re-entry: waiting for a turn this goroutine already holds (a Lock
	// would wait for good; LockWithin gives up), with both stacks.
	s1 := l.Lock("series", 8)
	if u, ok := l.LockWithin(ctx, "series", 8, 20*time.Millisecond); ok {
		u()
		t.Fatal("a turn already held was handed out again")
	}
	s1()
	got = found()[before+1:]
	if len(got) != 1 || !strings.Contains(got[0], "waited for series:8, which it already holds") ||
		strings.Count(got[0], "order_test.go") < 2 || !strings.Contains(got[0], "Taken first at:") {
		t.Fatalf("re-entry: %v", got)
	}
}
