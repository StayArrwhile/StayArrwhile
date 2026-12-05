package scheduler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
	"github.com/stayarrwhile/stayarrwhile/internal/jobs"
)

func TestNext(t *testing.T) {
	loc := time.FixedZone("London", 0)
	from := time.Date(2026, 11, 20, 10, 58, 0, 0, loc) // Fri
	tests := []struct {
		name     string
		interval time.Duration
		at       int
		want     time.Time
	}{
		{"plain interval", 15 * time.Minute, -1, from.Add(15 * time.Minute)},
		{"daily at 03:00", 24 * time.Hour, 180, time.Date(2026, 11, 21, 3, 0, 0, 0, loc)},
		{"daily at 11:00 later today", 24 * time.Hour, 660, time.Date(2026, 11, 20, 11, 0, 0, 0, loc)},
		{"every 2 days at 03:00", 48 * time.Hour, 180, time.Date(2026, 11, 22, 3, 0, 0, 0, loc)},
		{"weekly at 04:00", 168 * time.Hour, 240, time.Date(2026, 11, 27, 4, 0, 0, 0, loc)},
		{"anchor ignored below a day", 12 * time.Hour, 240, from.Add(12 * time.Hour)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Next(from, tt.interval, tt.at); !got.Equal(tt.want) {
				t.Fatalf("Next = %v, want %v", got, tt.want)
			}
		})
	}
}

func setup(t *testing.T) (*Scheduler, *jobs.Queue, *clock.Fake) {
	t.Helper()
	d := dbtest.Open(t)
	fake := clock.NewFake(time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	bus := events.New(fake.Now)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	q := jobs.New(d, bus, fake, log, map[string]int{"system": 1})
	for _, def := range Defaults {
		q.Register(jobs.Kind{Name: def.Kind, Label: def.Kind, Pool: "system", Handler: func(context.Context, *jobs.Run) error { return nil }})
	}
	s := New(d, q, bus, fake, log, Defaults)
	if err := s.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, q, fake
}

func TestRunDueAndEdit(t *testing.T) {
	ctx := context.Background()
	s, q, fake := setup(t)

	list, err := s.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 14 { // housekeeping is hidden; storm_warnings arrived in phase 4, indexer_health in 5, request_sync in 6, subtitle_missing in 7, health_checks and update_check in 9, file_facts in v0.3.2
		t.Fatalf("visible schedules = %d", len(list))
	}
	if list[0].Kind != "rss_sync" || list[0].IntervalS != 900 || len(list[0].OptionsS) != 5 {
		t.Fatalf("first = %+v", list[0])
	}

	// Nothing due yet; after a minute the unanchored ones are.
	s.RunDue(ctx)
	if active, _ := q.Active(ctx); len(active) != 0 {
		t.Fatalf("queued too early: %+v", active)
	}
	fake.Advance(2 * time.Minute)
	s.RunDue(ctx)
	active, _ := q.Active(ctx)
	kinds := map[string]bool{}
	for _, j := range active {
		kinds[j.Kind] = true
		if j.Trigger != jobs.TriggerSchedule {
			t.Fatalf("trigger = %q", j.Trigger)
		}
	}
	for _, k := range []string{"rss_sync", "missing_search", "upgrade_search", "disk_scan", "housekeeping"} {
		if !kinds[k] {
			t.Errorf("%s not queued; got %v", k, kinds)
		}
	}
	if kinds["backup"] || kinds["selftest"] || kinds["refresh_metadata"] {
		t.Errorf("anchored/manual schedules ran early: %v", kinds)
	}
	// Running again immediately does not double-queue.
	s.RunDue(ctx)
	if again, _ := q.Active(ctx); len(again) != len(active) {
		t.Fatalf("double queued: %d vs %d", len(again), len(active))
	}

	// Edit the RSS interval.
	v, err := s.Update(ctx, "rss_sync", 30*time.Minute, true)
	if err != nil {
		t.Fatal(err)
	}
	if v.IntervalS != 1800 || time.UnixMilli(v.NextRun).Sub(time.UnixMilli(v.LastRun)) != 30*time.Minute {
		t.Fatalf("after edit = %+v", v)
	}
	if _, err := s.Update(ctx, "rss_sync", 7*time.Minute, true); !errors.Is(err, ErrInterval) {
		t.Fatalf("odd interval err = %v", err)
	}
	if _, err := s.Update(ctx, "housekeeping", time.Hour, true); !errors.Is(err, ErrUnknown) {
		t.Fatalf("hidden edit err = %v", err)
	}

	// Run now queues the manual self-test and records it.
	jv, err := s.RunNow(ctx, "selftest")
	if err != nil {
		t.Fatal(err)
	}
	st, _ := s.Get(ctx, "selftest")
	if st.LastJobID != jv.ID || jv.Trigger != jobs.TriggerManual || st.NextRun != 0 {
		t.Fatalf("selftest = %+v job=%+v", st, jv)
	}
}

// TestRefreshAtAQuietMinute is item 114: the metadata refresh ran at 04:00
// sharp, when MusicBrainz answers "busy" to everyone's schedules, and the
// music library didn't refresh for a week. It runs at a minute of the
// night chosen once per install, never on a quarter hour; an install
// still at 04:00 moves once.
func TestRefreshAtAQuietMinute(t *testing.T) {
	ctx := context.Background()
	s, _, _ := setup(t)
	at := func() int64 {
		sc, err := s.db.Q.GetSchedule(ctx, "refresh_metadata")
		if err != nil {
			t.Fatal(err)
		}
		return sc.AtMinute
	}
	first := at()
	if first < 120 || first >= 300 || first%15 == 0 {
		t.Fatalf("refresh at minute %d", first)
	}
	// A restart keeps it.
	s.Rand = func(n int) int { return n - 1 }
	if err := s.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	if got := at(); got != first {
		t.Fatalf("a restart moved it from %d to %d", first, got)
	}
	// An install from before, at 04:00, moves once; a quarter hour is skipped.
	if _, err := s.db.SQL.Exec(`UPDATE schedules SET at_minute = 240 WHERE kind = 'refresh_metadata'`); err != nil {
		t.Fatal(err)
	}
	picks := []int{60, 61}
	s.Rand = func(int) int { p := picks[0]; picks = picks[1:]; return p }
	if err := s.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	sc, _ := s.db.Q.GetSchedule(ctx, "refresh_metadata")
	if sc.AtMinute != 181 {
		t.Fatalf("an old install's refresh at minute %d, want 181 (03:01)", sc.AtMinute)
	}
	if next := time.UnixMilli(sc.NextRun).In(time.Local); next.Hour() != 3 || next.Minute() != 1 {
		t.Fatalf("next run %v", next)
	}
}
