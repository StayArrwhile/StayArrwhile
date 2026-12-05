package itemlock

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestItemLocksTakeTurnsPerItem(t *testing.T) {
	var l Locks
	var inside, most atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer l.Lock("film", 7)()
			n := inside.Add(1)
			for {
				m := most.Load()
				if n <= m || most.CompareAndSwap(m, n) {
					break
				}
			}
			inside.Add(-1)
		}()
	}
	wg.Wait()
	if most.Load() != 1 {
		t.Errorf("%d holders of one item's lock at once, want 1", most.Load())
	}
	// Another item doesn't wait for this one.
	unlock := l.Lock("film", 7)
	done := make(chan struct{})
	go func() { l.Lock("film", 8)(); l.Lock("album", 7)(); close(done) }()
	<-done
	unlock()
	if len(l.m) != 0 {
		t.Errorf("%d locks kept after everyone left, want 0", len(l.m))
	}
}

func TestTryLockTakesAFreeTurnAndNeverWaits(t *testing.T) {
	var l Locks
	unlock, ok := l.TryLock("film", 7)
	if !ok {
		t.Fatal("a free item's turn wasn't taken")
	}
	if _, ok := l.TryLock("film", 7); ok {
		t.Fatal("a held item's turn was taken again")
	}
	other, ok := l.TryLock("series", 7)
	if !ok {
		t.Fatal("another item's turn wasn't taken")
	}
	other()
	unlock()
	again, ok := l.TryLock("film", 7)
	if !ok {
		t.Fatal("the turn wasn't free once given back")
	}
	again()
	if len(l.m) != 0 {
		t.Errorf("%d locks kept after everyone left, want 0", len(l.m))
	}
}

func TestLockWithinWaitsOnlySoLong(t *testing.T) {
	var l Locks
	ctx := context.Background()
	held := l.Lock("film", 7)
	if _, ok := l.LockWithin(ctx, "film", 7, 20*time.Millisecond); ok {
		t.Fatal("a held turn was taken")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, ok := l.LockWithin(cancelled, "film", 7, time.Hour); ok {
		t.Fatal("a held turn was taken after the context ended")
	}
	got := make(chan func(), 1)
	go func() {
		unlock, ok := l.LockWithin(ctx, "film", 7, time.Minute)
		if !ok {
			unlock = nil
		}
		got <- unlock
	}()
	held()
	unlock := <-got
	if unlock == nil {
		t.Fatal("the turn given back wasn't taken by the one waiting")
	}
	unlock()
	unlock() // a second call gives back nothing more
	if len(l.m) != 0 {
		t.Errorf("%d locks kept after everyone left, want 0", len(l.m))
	}
}
