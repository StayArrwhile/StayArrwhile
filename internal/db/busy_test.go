package db

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetryBusy(t *testing.T) {
	busy := errors.New("database is locked (5) (SQLITE_BUSY)")
	other := errors.New("no such table")
	calls := 0
	err := RetryBusy(context.Background(), time.Minute, func() error {
		calls++
		if calls < 3 {
			return busy
		}
		return nil
	})
	if err != nil || calls != 3 {
		t.Errorf("a write that is busy twice: err %v after %d calls, want nil after 3", err, calls)
	}
	calls = 0
	if err := RetryBusy(context.Background(), time.Minute, func() error { calls++; return other }); !errors.Is(err, other) || calls != 1 {
		t.Errorf("another error: %v after %d calls, want it back at once", err, calls)
	}
	// It gives up at the limit, and when the context ends.
	if err := RetryBusy(context.Background(), 0, func() error { return busy }); !IsBusy(err) {
		t.Errorf("past the limit: %v, want the busy error", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := RetryBusy(ctx, time.Minute, func() error { return busy }); !IsBusy(err) {
		t.Errorf("cancelled: %v, want the busy error", err)
	}
	if IsBusy(nil) || IsBusy(other) {
		t.Error("IsBusy took another error for busy")
	}
}
