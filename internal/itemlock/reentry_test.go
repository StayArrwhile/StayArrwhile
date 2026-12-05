package itemlock_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// TestATurnAskedForAgainNeverWaits is the production side of the re-entry
// check (F35 stage 2, on the order check's hooks): itemlock hands out one
// token per title, so a goroutine asking for a turn it already holds waited
// for good, and the title and its job with it. Now LockWithin says no at
// once, and Lock, which can't say no, goes on inside the turn its caller
// holds without giving it back early; each logs an error with where the
// turn was taken and where it was asked for again. Class: every wait for a
// turn (Lock, LockWithin) by the goroutine that holds it; the order check
// fails every app test that does it, this guards production.
func TestATurnAskedForAgainNeverWaits(t *testing.T) {
	var logs syncBuffer
	l := &itemlock.Locks{Log: slog.New(slog.NewTextHandler(&logs, nil))}
	ctx := context.Background()

	// The holder runs on its own goroutine, so a wait that never ends fails
	// the test instead of hanging it.
	done := make(chan struct{})
	go func() {
		defer close(done)
		outer := l.Lock("series", 8)
		defer outer()
		start := time.Now()
		if u, ok := l.LockWithin(ctx, "series", 8, 10*time.Second); ok {
			u()
			t.Error("LockWithin handed out again a turn its caller holds")
		}
		if waited := time.Since(start); waited > 2*time.Second {
			t.Errorf("LockWithin waited %s for a turn its caller holds", waited)
		}
		l.Lock("series", 8)() // went on inside the turn; its unlock gives nothing back
		other := make(chan bool)
		go func() {
			u, ok := l.TryLock("series", 8)
			if ok {
				u()
			}
			other <- ok
		}()
		if <-other {
			t.Error("the inner Lock's unlock gave back the turn its caller still holds")
		}
	}()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
		t.Fatal("a goroutine asking for a turn it holds waited for good")
	}

	// Given back, the turn is anyone's, and another goroutine asking while
	// it's held waits as before: it isn't taken for the holder (the log
	// count below stays at two).
	u, ok := l.TryLock("series", 8)
	if !ok {
		t.Fatal("the turn wasn't given back")
	}
	waited := make(chan bool)
	go func() {
		u2, ok := l.LockWithin(ctx, "series", 8, 5*time.Second)
		if ok {
			u2()
		}
		waited <- ok
	}()
	u()
	if !<-waited {
		t.Error("another goroutine's wait was refused as if it held the turn")
	}

	got := logs.String()
	if n := strings.Count(got, "asked for again by the work that holds it"); n != 2 {
		t.Fatalf("logged %d re-entries, want 2 (LockWithin and Lock): %s", n, got)
	}
	for _, want := range []string{"level=ERROR", "kind=series", "id=8", "refused", "going on inside the turn it holds", "taken_at=", "asked_at="} {
		if !strings.Contains(got, want) {
			t.Errorf("the log lacks %q: %s", want, got)
		}
	}
	if strings.Count(got, "reentry_test.go") < 4 {
		t.Errorf("the stacks don't say where the turn was taken and asked for: %s", got)
	}
}

// TestAGoroutineTheHolderStartsIsNotTheHolder: the guard's holder check is
// exact, per goroutine. A goroutine the holder starts inside its turn is
// another goroutine: its Lock or LockWithin waits for the turn like any
// other, and gets it only once the holder gives it back; it never goes in
// on the holder's turn, and nothing is logged.
func TestAGoroutineTheHolderStartsIsNotTheHolder(t *testing.T) {
	var logs syncBuffer
	l := &itemlock.Locks{Log: slog.New(slog.NewTextHandler(&logs, nil))}
	waiting := make(chan struct{}, 8)
	itemlock.SetWaitHook(func(string, int64) { waiting <- struct{}{} })
	t.Cleanup(func() { itemlock.SetWaitHook(nil) })
	for _, how := range []string{"Lock", "LockWithin"} {
		outer := l.Lock("film", 1)
		<-waiting // the holder's own ask, for a free turn
		var given atomic.Bool
		got := make(chan bool, 1)
		go func() { // started by the holder, inside its turn
			if how == "Lock" {
				u := l.Lock("film", 1)
				got <- given.Load()
				u()
				return
			}
			u, ok := l.LockWithin(context.Background(), "film", 1, time.Minute)
			if !ok {
				got <- false
				return
			}
			got <- given.Load()
			u()
		}()
		select {
		case <-waiting: // it waits, as it must
		case <-got:
			outer()
			t.Fatalf("%s from a goroutine the holder started didn't wait: it went in on the holder's turn, or was refused", how)
		}
		given.Store(true)
		outer()
		if !<-got {
			t.Errorf("%s from a goroutine the holder started got the turn before the holder gave it back", how)
		}
	}
	if strings.Contains(logs.String(), "asked for again") {
		t.Errorf("a goroutine the holder started was logged as the holder: %s", logs.String())
	}
}

// TestTheInnerGiveBackKeepsTheOuterTurn: when Lock goes on inside a turn
// its caller holds, the inner unlock gives nothing back. The turn stays
// the outer's, and no other goroutine gets it until the outer gives it
// back. Then the goroutine that held it isn't its holder any more: asked
// again while another holds it, it waits for that one.
func TestTheInnerGiveBackKeepsTheOuterTurn(t *testing.T) {
	l := &itemlock.Locks{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	takeElsewhere := func() func() {
		got := make(chan func())
		go func() {
			u, ok := l.TryLock("album", 3)
			if !ok {
				u = nil
			}
			got <- u
		}()
		return <-got
	}
	outer := l.Lock("album", 3)
	inner := l.Lock("album", 3) // goes on inside the turn
	inner()
	inner()
	if u := takeElsewhere(); u != nil {
		u()
		t.Fatal("another goroutine took the turn after the inner give-back, while the outer still held it")
	}
	outer()
	other := takeElsewhere()
	if other == nil {
		t.Fatal("the turn wasn't free once the outer gave it back")
	}
	waiting := make(chan struct{}, 1)
	itemlock.SetWaitHook(func(string, int64) { waiting <- struct{}{} })
	t.Cleanup(func() { itemlock.SetWaitHook(nil) })
	var given atomic.Bool
	go func() {
		<-waiting
		given.Store(true)
		other()
	}()
	again := l.Lock("album", 3) // the former holder: it waits for the other
	if !given.Load() {
		t.Error("the goroutine that gave its turn back went in on another goroutine's turn")
	}
	again()
}
