package itemlock

import (
	"bytes"
	"fmt"
	"runtime"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
)

// The order check (F35 stage 2, for tests): turns wait without end (a move
// holds one for hours), so a goroutine that holds a title's turn and waits
// for another must ask in one order, by kind then id, as a move takes an
// artist's albums; two paths asking in opposite orders would wait on each
// other for good. And itemlock isn't re-entrant: a goroutine waiting for a
// turn it already holds waits for good. CheckOrder turns the check on;
// every wait out of order is recorded with its stack, and every wait for a
// turn already held with both stacks (the one that took it, the one asking
// again). TryLock never waits, so it is never out of order. Off, it costs
// one atomic load a turn.

var checking atomic.Bool

var order struct {
	mu   sync.Mutex
	held map[int64][]heldTurn // by goroutine
	bad  []string
}

// heldTurn is a turn a goroutine holds, with the stack that took it.
type heldTurn struct {
	key   orderKey
	stack []byte
}

type orderKey struct {
	kind string
	id   int64
}

func (a orderKey) before(b orderKey) bool {
	return a.kind < b.kind || (a.kind == b.kind && a.id < b.id)
}

func (a orderKey) String() string { return a.kind + ":" + strconv.FormatInt(a.id, 10) }

// CheckOrder turns the order check on for the rest of the process and
// returns what it has found so far, each with the stacks that asked.
func CheckOrder() (found func() []string) {
	checking.Store(true)
	return func() []string {
		order.mu.Lock()
		defer order.mu.Unlock()
		return append([]string(nil), order.bad...)
	}
}

// goroutineID reads the current goroutine's id from its stack header.
func goroutineID() int64 {
	var buf [64]byte
	b := buf[:runtime.Stack(buf[:], false)]
	b = bytes.TrimPrefix(b, []byte("goroutine "))
	if i := bytes.IndexByte(b, ' '); i > 0 {
		id, _ := strconv.ParseInt(string(b[:i]), 10, 64)
		return id
	}
	return 0
}

// asking is told a goroutine is about to wait for kind:id's turn.
func asking(kind string, id int64) {
	if !checking.Load() {
		return
	}
	k := orderKey{kind, id}
	g := goroutineID()
	order.mu.Lock()
	defer order.mu.Unlock()
	for _, h := range order.held[g] {
		if h.key == k {
			order.bad = append(order.bad, fmt.Sprintf(
				"a goroutine waited for %s, which it already holds (itemlock isn't re-entrant, so this wait never ends).\nTaken first at:\n%s\nAsked again at:\n%s",
				k, h.stack, debug.Stack()))
			return
		}
		if !h.key.before(k) {
			order.bad = append(order.bad, fmt.Sprintf("a goroutine holding %s waited for %s, out of order (by kind, then id):\n%s",
				h.key, k, debug.Stack()))
			return
		}
	}
}

// taken records that the current goroutine has kind:id's turn, and returns
// what forgets it when the turn is given back (from any goroutine).
func taken(kind string, id int64) func() {
	if !checking.Load() {
		return func() {}
	}
	k := orderKey{kind, id}
	g := goroutineID()
	order.mu.Lock()
	if order.held == nil {
		order.held = map[int64][]heldTurn{}
	}
	order.held[g] = append(order.held[g], heldTurn{k, debug.Stack()})
	order.mu.Unlock()
	return func() {
		order.mu.Lock()
		defer order.mu.Unlock()
		hs := order.held[g]
		for i, h := range hs {
			if h.key == k {
				order.held[g] = append(hs[:i:i], hs[i+1:]...)
				break
			}
		}
		if len(order.held[g]) == 0 {
			delete(order.held, g)
		}
	}
}
