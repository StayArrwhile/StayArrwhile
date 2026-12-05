package subtitles

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

func syncService(t *testing.T) *Service {
	t.Helper()
	d := dbtest.Open(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	q := jobs.New(d, events.New(time.Now), clock.Real{}, log, nil)
	s := &Service{DB: d, Clock: clock.Real{}, Log: log, Jobs: q}
	s.Register(q)
	return s
}

// TestSyncsRunOneAtATime is field notes item 58: syncs started together
// run one after another, and Activity shows the one running with how long
// it is likely to take.
func TestSyncsRunOneAtATime(t *testing.T) {
	s := syncService(t)
	ctx := context.Background()
	// A two-hour, 10 GB film: gentle reads it at 15× real time (8 min),
	// slower than the 25 MB/s assumed for the disk (about 7 min), plus alass.
	film := FileRef{MediaFileID: 7, Kind: "film", Title: "Northlight", Size: 10 << 30, MediaInfo: `{"durationS":7200}`}
	if got := s.expected(film, true); got != 8*time.Minute+syncOverhead {
		t.Fatalf("expected gentle = %s", got)
	}
	if got := s.expected(film, false); got != (410*time.Second)+syncOverhead {
		t.Fatalf("expected normal = %s", got)
	}

	var running, most, done atomic.Int32
	release := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.gated(ctx, film, "en", func() error {
				n := running.Add(1)
				for {
					m := most.Load()
					if n <= m || most.CompareAndSwap(m, n) {
						break
					}
				}
				<-release
				running.Add(-1)
				done.Add(1)
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	for i := 0; i < 3; i++ {
		deadline := time.Now().Add(5 * time.Second)
		for running.Load() != 1 {
			if time.Now().After(deadline) {
				t.Fatalf("sync %d never started", i+1)
			}
			time.Sleep(time.Millisecond)
		}
		q, err := s.Syncs(ctx)
		if err != nil || q.Running == nil || q.Running.Title != "Northlight" || q.Running.Lang != "en" || q.Running.ExpectedS <= 0 || q.Running.StartedAt == 0 {
			t.Fatalf("Activity while syncing: %+v, %v", q.Running, err)
		}
		release <- struct{}{}
		deadline = time.Now().Add(5 * time.Second)
		for done.Load() != int32(i+1) && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
	}
	wg.Wait()
	if most.Load() != 1 {
		t.Fatalf("%d syncs ran at once, want 1", most.Load())
	}
	if q, _ := s.Syncs(ctx); q.Running != nil {
		t.Fatalf("still running: %+v", q.Running)
	}
	// It learned from the three (each far quicker than estimated here).
	if got := s.expected(film, true); got >= 8*time.Minute {
		t.Fatalf("estimate didn't learn: %s", got)
	}
}

// TestCancelAllSyncs: Activity counts the queued syncs, and Cancel all
// cancels every one.
func TestCancelAllSyncs(t *testing.T) {
	s := syncService(t)
	ctx := context.Background()
	for i := 1; i <= 4; i++ {
		if _, _, err := s.Jobs.Enqueue(ctx, JobResync, map[string]any{"subtitleId": i}, jobs.EnqueueOptions{Trigger: jobs.TriggerManual}); err != nil {
			t.Fatal(err)
		}
	}
	q, err := s.Syncs(ctx)
	if err != nil || q.QueuedCount != 4 || len(q.Queued) != 4 || q.Queued[0].JobID == 0 {
		t.Fatalf("queued = %+v, %v", q, err)
	}
	n, err := s.CancelSyncs(ctx)
	if err != nil || n != 4 {
		t.Fatalf("cancelled %d, %v", n, err)
	}
	if q, _ := s.Syncs(ctx); q.QueuedCount != 0 {
		t.Fatalf("after Cancel all: %+v", q)
	}
}
