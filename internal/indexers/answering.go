package indexers

// An indexer's states, as Status.State (and openapi.yaml's IndexerStatus)
// name them. Every place that sets one uses these (item 165).
const (
	StateHealthy  = "healthy"
	StateSlow     = "slow"
	StateFailing  = "failing"
	StateBackoff  = "backoff"
	StateNeedsYou = "needs_you"
	StateLimited  = "limited"
	StateDisabled = "disabled"
)

// Answering reports whether a switched-on indexer in this state is still
// searched: healthy, slow, failing (it rests only after
// FailuresBeforeRest failures in a row), at its hourly limit, or resting
// for a rate limit (it asked to slow down). The web's online() says the
// same. Item 165: Home's summary, the weekly digest and System health each
// counted their own set, so Home read "2 of 6" over "All 6 answering"
// (item 118's class).
func Answering(state, reason string) bool {
	switch state {
	case StateHealthy, StateSlow, StateFailing, StateLimited:
		return true
	case StateBackoff:
		return reason == ReasonRateLimited
	}
	return false
}

// Standing is how Home's summary counts an indexer: each one exactly once.
type Standing int

const (
	// StandingOff: switched off; counted apart from the others.
	StandingOff Standing = iota
	// StandingUp: answering (Answering).
	StandingUp
	// StandingResting: resting after errors; it comes back by itself.
	StandingResting
	// StandingWaiting: waiting on the owner (a sign-in, a captcha, a key).
	StandingWaiting
)

// StandingOf places an indexer for the summary: up, resting and waiting
// always add up to the switched-on indexers.
func StandingOf(enabled bool, state, reason string) Standing {
	switch {
	case !enabled || state == StateDisabled:
		return StandingOff
	case Answering(state, reason):
		return StandingUp
	case state == StateNeedsYou:
		return StandingWaiting
	}
	return StandingResting
}

// Tally counts indexers by standing.
type Tally struct{ Up, Resting, Waiting, Off int }

// On is how many are switched on: Up + Resting + Waiting.
func (t Tally) On() int { return t.Up + t.Resting + t.Waiting }

// Count tallies a list of indexers.
func Count(ixs []Indexer) Tally {
	var t Tally
	for _, ix := range ixs {
		switch StandingOf(ix.Enabled, ix.Status.State, ix.Status.Reason) {
		case StandingUp:
			t.Up++
		case StandingResting:
			t.Resting++
		case StandingWaiting:
			t.Waiting++
		default:
			t.Off++
		}
	}
	return t
}
