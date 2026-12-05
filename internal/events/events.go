// Package events is the in-process pub/sub bus. Everything that changes
// state publishes an event; subscribers (SSE, notifier, media-server
// refresher, history writer…) react to them.
//
// A subscriber made with Subscribe that falls behind loses events rather
// than stalling the publisher, and can ask how many (TakeDropped): right
// for a browser stream. One made with SubscribeQueued, for code that acts
// on every event, has them queued instead.
package events

import (
	"sync"
	"sync/atomic"
	"time"
)

// Event types published in phase 1. Later phases add their own.
const (
	JobProgress     = "job.progress"
	ScheduleChanged = "schedule.changed"
	SettingsChanged = "settings.changed"
	HealthChanged   = "health.changed"
	SetupChanged    = "setup.changed"
	// Resync is sent to a browser stream that missed events, in place of
	// them: the page refetches what it shows (v0.2.3).
	Resync = "resync"
)

// Audience says who may receive an event over SSE.
type Audience int

const (
	// Admins only: owner and admin roles (the default).
	Admins Audience = iota
	// Everyone signed in, including members and kids.
	Everyone
)

// Event is one published fact.
type Event struct {
	ID       uint64    `json:"id"`
	Type     string    `json:"type"`
	At       time.Time `json:"at"`
	Data     any       `json:"data"`
	Audience Audience  `json:"-"`
}

// QueueLimit is how many events wait for one queued subscriber before the
// bus gives up and drops (and counts) the rest. A subscriber that far
// behind is stuck, not slow; without a limit it would take the process's
// memory with it.
const QueueLimit = 50_000

// Bus fans events out to subscribers. Publishing never blocks: a slow
// subscriber loses events (counted in Dropped) rather than stalling jobs,
// unless it asked for a queue (SubscribeQueued).
type Bus struct {
	mu      sync.RWMutex
	subs    map[*Subscription]struct{}
	seq     atomic.Uint64
	dropped atomic.Uint64
	now     func() time.Time
}

// Subscription receives events on C until Close.
type Subscription struct {
	C      chan Event
	bus    *Bus
	once   sync.Once
	filter func(Event) bool
	// dropped counts deliveries this subscriber missed since TakeDropped.
	dropped atomic.Uint64

	// Queued subscriptions only: events wait in queue until the reader
	// takes them from C.
	queued bool
	qmu    sync.Mutex
	queue  []Event
	more   chan struct{} // signals the pump: the queue isn't empty
	done   chan struct{} // closed by Close
}

// New returns a bus. now supplies event timestamps.
func New(now func() time.Time) *Bus {
	return &Bus{subs: map[*Subscription]struct{}{}, now: now}
}

// Subscribe returns a subscription with the given buffer. filter may be
// nil. When the buffer is full, further events are dropped and counted:
// right for a browser stream, which can refetch (see TakeDropped). Code
// that must act on every event uses SubscribeQueued.
func (b *Bus) Subscribe(buffer int, filter func(Event) bool) *Subscription {
	s := &Subscription{C: make(chan Event, buffer), bus: b, filter: filter}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	return s
}

// SubscribeQueued returns a subscription that doesn't lose events while
// its reader is busy: they wait in a queue (up to QueueLimit) and arrive on
// C in order. For in-process subscribers that act on events (send a
// notification, refresh a media server, move a request on), where a
// dropped event is work that never happens (v0.2.3, hardening E1–E4).
func (b *Bus) SubscribeQueued(filter func(Event) bool) *Subscription {
	s := &Subscription{C: make(chan Event), bus: b, filter: filter, queued: true,
		more: make(chan struct{}, 1), done: make(chan struct{})}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	go s.pump()
	return s
}

// pump moves queued events to C, one at a time, until Close.
func (s *Subscription) pump() {
	defer close(s.C)
	for {
		s.qmu.Lock()
		var e Event
		have := len(s.queue) > 0
		if have {
			e = s.queue[0]
			s.queue[0] = Event{}
			s.queue = s.queue[1:]
			if len(s.queue) == 0 {
				s.queue = nil // let a burst's backing array go
			}
		}
		s.qmu.Unlock()
		if !have {
			select {
			case <-s.more:
				continue
			case <-s.done:
				return
			}
		}
		select {
		case s.C <- e:
		case <-s.done:
			return
		}
	}
}

// Close unsubscribes and closes C.
func (s *Subscription) Close() {
	s.once.Do(func() {
		s.bus.mu.Lock()
		delete(s.bus.subs, s)
		if s.queued {
			close(s.done) // the pump closes C as it leaves
		} else {
			close(s.C)
		}
		s.bus.mu.Unlock()
	})
}

// TakeDropped returns how many events this subscriber missed since the
// last call, and resets the count.
func (s *Subscription) TakeDropped() uint64 { return s.dropped.Swap(0) }

// Waiting is how many events are queued for a queued subscriber.
func (s *Subscription) Waiting() int {
	s.qmu.Lock()
	defer s.qmu.Unlock()
	return len(s.queue)
}

// Publish sends an event to every subscriber and returns it with its ID.
func (b *Bus) Publish(typ string, aud Audience, data any) Event {
	e := Event{ID: b.seq.Add(1), Type: typ, At: b.now().UTC(), Data: data, Audience: aud}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for s := range b.subs {
		if s.filter != nil && !s.filter(e) {
			continue
		}
		if s.queued {
			s.qmu.Lock()
			full := len(s.queue) >= QueueLimit
			if !full {
				s.queue = append(s.queue, e)
			}
			s.qmu.Unlock()
			if full {
				s.dropped.Add(1)
				b.dropped.Add(1)
				continue
			}
			select {
			case s.more <- struct{}{}:
			default:
			}
			continue
		}
		select {
		case s.C <- e:
		default:
			s.dropped.Add(1)
			b.dropped.Add(1)
		}
	}
	return e
}

// Dropped reports how many deliveries were skipped because a subscriber
// was full.
func (b *Bus) Dropped() uint64 { return b.dropped.Load() }

// Subscribers reports the current subscriber count.
func (b *Bus) Subscribers() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs)
}
