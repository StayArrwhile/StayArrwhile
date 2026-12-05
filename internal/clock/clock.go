// Package clock abstracts "now" so services can be tested and so the dev
// server can run on the fixture date (Fri 20 Nov 2026 10:58 Europe/London).
package clock

import (
	"sync"
	"time"
)

// Clock returns the current time.
type Clock interface {
	Now() time.Time
}

// Real is the wall clock.
type Real struct{}

// Now returns time.Now().
func (Real) Now() time.Time { return time.Now() }

// Offset is a clock that starts at a fixed instant and then advances with the
// wall clock. It keeps sessions, schedules and SSE behaving normally while
// showing the fixture date in the UI.
type Offset struct {
	delta time.Duration
}

// NewOffset returns a clock whose Now() is start at the moment of creation.
func NewOffset(start time.Time) *Offset {
	return &Offset{delta: time.Until(start)}
}

// Now returns the shifted time.
func (o *Offset) Now() time.Time { return time.Now().Add(o.delta) }

// Fake is a manually advanced clock for tests.
type Fake struct {
	mu  sync.Mutex
	now time.Time
}

// NewFake returns a fake clock set to t.
func NewFake(t time.Time) *Fake { return &Fake{now: t} }

// Now returns the fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Advance moves the fake clock forward.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

// Set moves the fake clock to t.
func (f *Fake) Set(t time.Time) {
	f.mu.Lock()
	f.now = t
	f.mu.Unlock()
}
