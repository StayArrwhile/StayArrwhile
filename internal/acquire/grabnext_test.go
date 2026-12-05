package acquire

import (
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
	"github.com/stayarrwhile/stayarrwhile/internal/downloads"
)

// TestGrabBestNeverPassesOverADelayHeldRelease is item 182.1's class:
// picking a release from Evaluate's list never gets round the delay
// profile. While the best release is held, nothing worse is grabbed and
// the best is the hold; after a refusal at the grab, the next release is
// checked with the delay too, and the first held one stops the search.
func TestGrabBestNeverPassesOverADelayHeldRelease(t *testing.T) {
	s := &Service{Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	rel := func(title string) decision.Decision {
		return decision.Decision{Candidate: decision.Candidate{Title: title, GUID: title}}
	}
	until := time.Now().Add(time.Hour)
	never := func(decision.Decision) (time.Time, bool) { return time.Time{}, false }
	heldIf := func(title string) func(decision.Decision) (time.Time, bool) {
		return func(d decision.Decision) (time.Time, bool) { return until, d.Candidate.Title == title }
	}
	var tried []string
	refusing := func(refused ...string) func(decision.Decision) (dbgen.Download, error) {
		return func(d decision.Decision) (dbgen.Download, error) {
			tried = append(tried, d.Candidate.Title)
			if slices.Contains(refused, d.Candidate.Title) {
				return dbgen.Download{}, downloads.ErrSameFailed
			}
			return dbgen.Download{Title: d.Candidate.Title}, nil
		}
	}
	best, next, worst := rel("best"), rel("next"), rel("worst")
	best.Recommended = true

	// The best release held by Evaluate's delay (ds[0]): nothing is grabbed.
	heldBest := best
	heldBest.PendingUntil = until
	heldBest.Rejections = []decision.Rejection{{Code: decision.CodeDelayPending}}
	tried = nil
	_, ok, hold, err := s.grabBest("Northlight", []decision.Decision{heldBest, next, worst}, never, refusing())
	if ok || err != nil || hold == nil || hold.Candidate.Title != "best" || len(tried) != 0 {
		t.Errorf("best held: ok %v, err %v, hold %v, tried %v; want nothing grabbed and the best held", ok, err, hold, tried)
	}

	// The best refused at the grab, the next held: the search stops there.
	tried = nil
	_, ok, hold, err = s.grabBest("Northlight", []decision.Decision{best, next, worst}, heldIf("next"), refusing("best"))
	if ok || err != nil || hold == nil || hold.Candidate.Title != "next" || !hold.PendingUntil.Equal(until) || !slices.Equal(tried, []string{"best"}) {
		t.Errorf("next held after a refusal: ok %v, err %v, hold %v, tried %v; want the next held and the worst untried", ok, err, hold, tried)
	}

	// The best refused, the next free: the next is grabbed.
	tried = nil
	dl, ok, hold, err := s.grabBest("Northlight", []decision.Decision{best, next, worst}, never, refusing("best"))
	if !ok || err != nil || hold != nil || dl.Title != "next" || !slices.Equal(tried, []string{"best", "next"}) {
		t.Errorf("next free after a refusal: ok %v, err %v, hold %v, grabbed %q, tried %v; want the next grabbed", ok, err, hold, dl.Title, tried)
	}
}
