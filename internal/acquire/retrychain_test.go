package acquire

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers"
)

// Field notes item 119: a search that missed an indexer was queued again
// for when it could be asked, and again, for as long as an outage lasted
// (FlareSolverr stopped: the same 25 titles every few minutes for a day).
// Each title's chain now stops after MaxRetryChain tries; the next
// scheduled search picks it up, and the note says so.
func TestARetryChainStops(t *testing.T) {
	var queued []map[string]any
	s := &Service{Clock: clock.NewFake(time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)), Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Retry: func(_ context.Context, _ string, args map[string]any, _ time.Time) (bool, error) {
			queued = append(queued, args)
			return true, nil
		}}
	resting := []indexers.Result{
		{IndexerID: 1, Indexer: "YTS"},
		{IndexerID: 2, Indexer: "EXT", Skipped: "EXT resting", Gap: "EXT resting until 15:05", RetryAt: s.Clock.Now().Add(5 * time.Minute).UnixMilli()},
	}
	for try := 0; try < MaxRetryChain; try++ {
		ctx := WithRetryTries(context.Background(), try)
		_, note := s.withGaps(ctx, resting, "", "", "film_search", map[string]any{"filmId": 7})
		if !strings.Contains(note, "searching again at") {
			t.Fatalf("try %d: %q", try, note)
		}
		if got := queued[len(queued)-1]["tries"]; got != try+1 {
			t.Fatalf("try %d queued with tries %v", try, got)
		}
	}
	ctx := WithRetryTries(context.Background(), MaxRetryChain)
	_, note := s.withGaps(ctx, resting, "", "", "film_search", map[string]any{"filmId": 7})
	if len(queued) != MaxRetryChain || !strings.Contains(note, "next scheduled search") {
		t.Fatalf("after %d tries: %d queued, note %q", MaxRetryChain, len(queued), note)
	}
}
