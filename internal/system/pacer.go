package system

import (
	"context"
	"time"
)

// Pacer makes a loop of file reads gentle (field notes item 58, Background
// work: Gentle): after every Every steps it rests as long as those steps
// took, so a disk scan uses the NAS at most half the time. Off, it never
// rests. The zero Pacer is off.
type Pacer struct {
	On    bool
	Every int // steps between rests (0 = 25)

	n     int
	since time.Time
	// Rested is how long the pacer has rested in all.
	Rested time.Duration
}

// NewPacer returns a pacer that rests when gentle.
func NewPacer(gentle bool) *Pacer { return &Pacer{On: gentle} }

// Step marks one step done, resting if it is time to.
func (p *Pacer) Step(ctx context.Context) {
	if p == nil || !p.On {
		return
	}
	if p.since.IsZero() {
		p.since = time.Now()
	}
	p.n++
	every := p.Every
	if every <= 0 {
		every = 25
	}
	if p.n%every != 0 {
		return
	}
	d := time.Since(p.since)
	t := time.NewTimer(d)
	select {
	case <-t.C:
		p.Rested += d
	case <-ctx.Done():
		t.Stop()
	}
	p.since = time.Now()
}
