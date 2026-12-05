package itemlock

import (
	"log/slog"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
)

// The re-entry guard (F35 stage 2, built on the order check's hooks):
// itemlock isn't re-entrant, it hands out one token per title, so a
// goroutine that asks for a turn it already holds would wait for good, and
// the title, and the job holding it, with it. The order check (order.go)
// records that in tests; in production the guard sees it before any wait.
// LockWithin says no at once (its callers already handle a busy title);
// Lock, which can't say no, goes on inside the turn its caller holds, and
// its unlock gives nothing back. (TryLock never waits, and already says
// no.) Each logs an error with where the turn was taken and where it was
// asked for again, so the path is found and fixed. A turn is held by the
// goroutine that took it, and only by it: a goroutine the holder starts is
// another goroutine and waits like any other; nothing in the app hands a
// turn to another goroutine.

// waitHook, set only by tests (export_test.go), hears each goroutine that
// is about to wait for a turn, past the guard: it proves a goroutine other
// than the holder waits rather than going in. Off, one atomic load.
var waitHook atomic.Pointer[func(kind string, id int64)]

func waitingNow(kind string, id int64) {
	if f := waitHook.Load(); f != nil {
		(*f)(kind, id)
	}
}

// reentered reports whether goroutine g already holds e's turn, and logs
// it as the bug it is.
func (l *Locks) reentered(kind string, id int64, e *itemLock, g int64, then string) bool {
	l.mu.Lock()
	held, at := e.holder == g && g != 0, e.at
	l.mu.Unlock()
	if !held {
		return false
	}
	asked := make([]uintptr, 24)
	asked = asked[:runtime.Callers(3, asked)]
	log := l.Log
	if log == nil {
		log = slog.Default()
	}
	log.Error("itemlock: a title's turn asked for again by the work that holds it (a wait would never end); "+then,
		"kind", kind, "id", id, "taken_at", frames(at), "asked_at", frames(asked))
	return true
}

// frames is a short stack: each function with its file and line.
func frames(pcs []uintptr) string {
	var b strings.Builder
	fs := runtime.CallersFrames(pcs)
	for {
		f, more := fs.Next()
		if f.Function != "" {
			if b.Len() > 0 {
				b.WriteString(" < ")
			}
			file := f.File
			if i := strings.LastIndex(file, "/"); i >= 0 {
				file = file[i+1:]
			}
			b.WriteString(f.Function[strings.LastIndex(f.Function, "/")+1:] + " (" + file + ":" + strconv.Itoa(f.Line) + ")")
		}
		if !more {
			return b.String()
		}
	}
}
