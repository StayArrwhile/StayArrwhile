// Package itemlock gives each library item (a film, a series, an album)
// its own lock.
package itemlock

import (
	"context"
	"log/slog"
	"runtime"
	"strconv"
	"sync"
	"time"
)

// Locks gives each library item (a film, a series, an album) its own lock.
// The zero value is ready to use. The app keeps one, shared by everything
// that reads a title's files to decide or writes them (item 157 D-9):
// acquire holds a title's turn from "is anything already downloading for
// this?" to the grab being recorded, so two searches can't both see an
// empty queue and both grab (v0.2.3, hardening G1); the importer holds it
// while it places and records the title's files (audit R2-7); a move holds
// it while the title's folder moves (item 104). A search therefore never
// reads a title as having no file while its import commits.
type Locks struct {
	// Log takes the re-entry guard's error lines (reentry.go); nil logs to
	// slog's default.
	Log *slog.Logger

	mu sync.Mutex
	m  map[string]*itemLock
}

type itemLock struct {
	turn chan struct{} // holds a token while someone has the item's turn
	refs int
	// holder is the goroutine that has the turn (0 while no one has it),
	// and at where it took it, for the re-entry guard (reentry.go).
	holder int64
	at     []uintptr
}

// Lock waits for the item's turn and returns the function that ends it.
func (l *Locks) Lock(kind string, id int64) (unlock func()) {
	key, e := l.ref(kind, id)
	asking(kind, id)
	g := goroutineID()
	if l.reentered(kind, id, e, g, "going on inside the turn it holds") {
		// Lock can't say no, and a wait would never end: the caller's own
		// turn covers it, and the turn is given back by the caller's unlock.
		l.unref(key, e)
		return func() {}
	}
	waitingNow(kind, id)
	e.turn <- struct{}{}
	return l.took(key, e, g, taken(kind, id))
}

// TryLock takes the item's turn only if no one has it now: ok is false,
// and nothing is held, while someone else does (a title being moved, say,
// which a remove refuses rather than waits for).
func (l *Locks) TryLock(kind string, id int64) (unlock func(), ok bool) {
	key, e := l.ref(kind, id)
	g := goroutineID()
	select {
	case e.turn <- struct{}{}:
		return l.took(key, e, g, taken(kind, id)), true
	default:
		l.unref(key, e)
		return nil, false
	}
}

// LockWithin waits at most wait, and no longer than ctx lasts, for the
// item's turn: a search waits out another search or a quick import, but
// not a long copy or a move, which would hold up everything queued behind
// it. ok is false, and nothing is held, when the turn didn't come.
func (l *Locks) LockWithin(ctx context.Context, kind string, id int64, wait time.Duration) (unlock func(), ok bool) {
	key, e := l.ref(kind, id)
	asking(kind, id)
	g := goroutineID()
	if l.reentered(kind, id, e, g, "refused") {
		l.unref(key, e)
		return nil, false
	}
	waitingNow(kind, id)
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case e.turn <- struct{}{}:
		return l.took(key, e, g, taken(kind, id)), true
	case <-t.C:
	case <-ctx.Done():
	}
	l.unref(key, e)
	return nil, false
}

// Waiting says how many goroutines are in line for kind:id's turn now,
// besides the one holding it: a test knows by it that a caller is waiting
// before it acts.
func (l *Locks) Waiting(kind string, id int64) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.m[kind+":"+strconv.FormatInt(id, 10)]
	if e == nil {
		return 0
	}
	return e.refs - len(e.turn)
}

func (l *Locks) ref(kind string, id int64) (string, *itemLock) {
	key := kind + ":" + strconv.FormatInt(id, 10)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]*itemLock{}
	}
	e := l.m[key]
	if e == nil {
		e = &itemLock{turn: make(chan struct{}, 1)}
		l.m[key] = e
	}
	e.refs++
	return key, e
}

func (l *Locks) unref(key string, e *itemLock) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e.refs--; e.refs == 0 {
		delete(l.m, key)
	}
}

// took records the goroutine g has e's turn, and returns the function
// that ends it.
func (l *Locks) took(key string, e *itemLock, g int64, forget func()) func() {
	at := make([]uintptr, 24)
	at = at[:runtime.Callers(3, at)]
	l.mu.Lock()
	e.holder, e.at = g, at
	l.mu.Unlock()
	return l.unlocker(key, e, forget)
}

func (l *Locks) unlocker(key string, e *itemLock, forget func()) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			forget() // the order check (order.go)
			l.mu.Lock()
			e.holder, e.at = 0, nil
			l.mu.Unlock()
			<-e.turn
			l.unref(key, e)
		})
	}
}
