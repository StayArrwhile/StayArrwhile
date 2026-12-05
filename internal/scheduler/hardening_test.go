package scheduler

import (
	"context"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

// meanwhile runs f once, at the moment the scheduler queues a job: a bus
// filter runs inside Publish, which Enqueue calls between the scheduler's
// read of the schedule and its write. That is exactly where another
// goroutine's write lands on a busy install.
func meanwhile(t *testing.T, s *Scheduler, f func()) {
	t.Helper()
	done := false
	sub := s.bus.Subscribe(1, func(e events.Event) bool {
		if e.Type == events.JobProgress && !done {
			done = true
			f()
		}
		return false
	})
	t.Cleanup(sub.Close)
}

// TestRunNowKeepsANewerNextRun (v0.2.3, hardening S1): Run now read the
// schedule, queued the job, then wrote the next run back from that read.
// When the scheduler had advanced the schedule in between, the old,
// already-passed time was restored and the schedule fired again at once.
func TestRunNowKeepsANewerNextRun(t *testing.T) {
	ctx := context.Background()
	s, _, fake := setup(t)
	newer := fake.Now().Add(15 * time.Minute).UnixMilli()
	meanwhile(t, s, func() {
		// The scheduler's own run, advancing the schedule.
		if err := s.db.Q.MarkScheduleRun(ctx, dbgen.MarkScheduleRunParams{LastRun: fake.Now().UnixMilli(), NextRun: newer, Kind: "rss_sync"}); err != nil {
			t.Error(err)
		}
	})
	if _, err := s.RunNow(ctx, "rss_sync"); err != nil {
		t.Fatal(err)
	}
	got, err := s.db.Q.GetSchedule(ctx, "rss_sync")
	if err != nil {
		t.Fatal(err)
	}
	if got.NextRun != newer {
		t.Errorf("next run = %s, want the scheduler's %s kept", time.UnixMilli(got.NextRun).UTC(), time.UnixMilli(newer).UTC())
	}
	if got.LastJobID == nil {
		t.Error("Run now didn't record its job")
	}
}

// TestRunDueUsesTheIntervalAsSaved (v0.2.3, hardening S2): a due schedule's
// next run was computed from the interval read before its job was queued,
// so an interval the owner saved in between was ignored for one cycle.
func TestRunDueUsesTheIntervalAsSaved(t *testing.T) {
	ctx := context.Background()
	s, _, fake := setup(t)
	fake.Advance(16 * time.Minute) // rss_sync (every 15 min) is due
	meanwhile(t, s, func() {
		if _, err := s.db.SQL.Exec("UPDATE schedules SET interval_s = 3600 WHERE kind = 'rss_sync'"); err != nil {
			t.Error(err)
		}
	})
	s.RunDue(ctx)
	got, err := s.db.Q.GetSchedule(ctx, "rss_sync")
	if err != nil {
		t.Fatal(err)
	}
	if want := fake.Now().Add(time.Hour).UnixMilli(); got.NextRun != want {
		t.Errorf("next run = %s, want %s (an hour on, the interval just saved)", time.UnixMilli(got.NextRun).UTC(), time.UnixMilli(want).UTC())
	}
}

// TestFirstRunCanBeMoved: the schedules without a time of day first run a
// minute after the first start, or FirstRun after it when that is set (the
// app's tests push it far out so nothing runs by itself mid-test).
func TestFirstRunCanBeMoved(t *testing.T) {
	ctx := context.Background()
	s, _, fake := setup(t) // Ensure has run with the default
	got, err := s.db.Q.GetSchedule(ctx, "rss_sync")
	if err != nil || got.NextRun != fake.Now().Add(time.Minute).UnixMilli() {
		t.Fatalf("default first run = %s (%v), want a minute after start", time.UnixMilli(got.NextRun).UTC(), err)
	}
	if _, err := s.db.SQL.Exec("DELETE FROM schedules"); err != nil {
		t.Fatal(err)
	}
	s.FirstRun = 48 * time.Hour
	if err := s.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	got, err = s.db.Q.GetSchedule(ctx, "rss_sync")
	if err != nil || got.NextRun != fake.Now().Add(48*time.Hour).UnixMilli() {
		t.Errorf("first run = %s (%v), want 48 h after start", time.UnixMilli(got.NextRun).UTC(), err)
	}
	// A schedule with a time of day keeps it.
	backup, _ := s.db.Q.GetSchedule(ctx, "backup")
	if at := time.UnixMilli(backup.NextRun).In(time.Local); at.Hour() != 3 || at.Minute() != 0 {
		t.Errorf("the backup's first run moved to %s, want 03:00", at)
	}
}
