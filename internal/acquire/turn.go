package acquire

import (
	"context"
	"errors"
	"time"
)

// A search takes the title's turn on the app's one lock per title, which
// imports and moves take too (item 157 D-9): it must not read a title as
// having no file while its import commits, and grab it again.

// DefaultTurnWait is how long a search waits for a title's turn. Another
// search or a quick import is done well within it; a long copy or a move
// isn't, and waiting for those would hold up an RSS sync and every search
// queued behind it, so the search leaves that title for its next look.
const DefaultTurnWait = 30 * time.Second

// ErrBusy means a title's files are being imported or moved right now.
var ErrBusy = errors.New("this title's files are being imported or moved right now")

// busyReason is what a search says when it left a title for its next look.
const busyReason = "Its files are being imported or moved right now; the next search looks again"

// turnWait is how long a search waits for a title's turn: TurnWait, or
// DefaultTurnWait when 0.
func (s *Service) turnWait() time.Duration {
	if s.TurnWait > 0 {
		return s.TurnWait
	}
	return DefaultTurnWait
}

// passWait is how long a pass over many albums or held releases waits for
// one title's turn: not at all. A move holds every album of its artist at
// once, and a series' one turn for all its episodes, so a pass that waited
// for each in turn (the upgrade search, an artist's search, an RSS sync,
// the held releases coming due) stalled for the whole move, one album or
// episode after another. A busy title is left for the next pass, as the
// missing search's edition check already does.
const passWait time.Duration = 0

// free looks whether a title is free before a search asks the indexers
// (item 176): it waits for the title's turn as the decision does, then
// gives it straight back, holding nothing across the queries. A busy title
// (an import, a move, a refresh) is left for its rerun or the next pass,
// with a log line, and costs no indexer queries; the decision takes the
// turn again for itself. It returns ErrBusy, or ctx's error.
func (s *Service) free(ctx context.Context, kind string, id int64) error {
	return s.freeWithin(ctx, kind, id, s.turnWait())
}

// freeWithin is free, waiting at most wait (passWait: not at all).
func (s *Service) freeWithin(ctx context.Context, kind string, id int64, wait time.Duration) error {
	unlock, err := s.turnWithin(ctx, kind, id, wait)
	if err != nil {
		if errors.Is(err, ErrBusy) {
			s.Log.Info("a search left a busy title for its next look and asked no indexer", "kind", kind, "id", id)
		}
		return err
	}
	unlock()
	return nil
}

// turn waits for a title's turn, at most turnWait.
// It returns ErrBusy when the turn didn't come, or ctx's error.
func (s *Service) turn(ctx context.Context, kind string, id int64) (unlock func(), err error) {
	return s.turnWithin(ctx, kind, id, s.turnWait())
}

// turnWithin is turn, waiting at most wait; passWait doesn't wait at all.
func (s *Service) turnWithin(ctx context.Context, kind string, id int64, wait time.Duration) (unlock func(), err error) {
	var ok bool
	if wait <= passWait {
		unlock, ok = s.items().TryLock(kind, id)
	} else {
		unlock, ok = s.items().LockWithin(ctx, kind, id, wait)
	}
	if ok {
		return unlock, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, ErrBusy
}
