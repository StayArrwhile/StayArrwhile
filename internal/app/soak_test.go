package app_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"strconv"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestSoakAccelerated compresses days of StayArrwhile's schedules onto a
// fake clock (phase 9's soak item, accelerated variant): every schedule at
// its default interval (RSS every 15 min, health every 5, storms hourly,
// backups daily…) runs against the fakes, with the API read as a browser
// would, and goroutines and heap are sampled once a simulated day.
//
// It does NOT stand for a real 7-day soak: wall-clock effects (the Go
// garbage collector over days, SQLite WAL checkpoints, log rotation,
// timers, memory fragmentation) only show in real time. See
// docs/phases/phase-9-polish.md for how the soak item was run.
//
// STAYARR_SOAK_DAYS sets the days (default 0 = skipped; CI runs 2).
// STAYARR_SOAK_PROFILES=<dir> also writes a heap profile each simulated
// day (heap-day<N>.pprof), to see what any growth is made of.
func TestSoakAccelerated(t *testing.T) {
	days, _ := strconv.Atoi(os.Getenv("STAYARR_SOAK_DAYS"))
	if days <= 0 {
		t.Skip("set STAYARR_SOAK_DAYS")
	}
	start := time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC)
	fake := clock.NewFake(start)
	rels := []testfakes.Release{
		{Title: "Northlight.2024.1080p.WEB-DL.DDP5.1.H.264-FLUX", Size: 6 << 30, Age: 12 * time.Hour, Seeders: 80, TMDbID: 812001},
		{Title: "Halcyon.Road.2026.1080p.WEB-DL.DDP5.1.H.264-FLUX", Size: 5 << 30, Age: 2 * time.Hour, Seeders: 40, TMDbID: 812004},
	}
	w := newFilmWorld(t, rels, func(o *app.Options) {
		o.Clock = fake
		o.ScheduleFirstRun = time.Minute // as installed: the soak is about the schedules
	})
	w.torznab.Now = fake.Now
	ctx := context.Background()
	for _, tmdb := range []int{812001, 812004, 812008} {
		expect(t, w.c.do("POST", "/api/v1/films", map[string]any{"tmdbId": tmdb, "profileId": w.profiles["Any"], "monitored": true, "search": true}, nil), http.StatusCreated)
	}
	seedFilms(t, w.h, 100) // metadata refresh asks TMDB (the fake) at 20 a second for each

	idle := func() {
		deadline := time.Now().Add(2 * time.Minute)
		for time.Now().Before(deadline) {
			act, err := w.h.app.Jobs.Active(ctx)
			if err == nil && len(act) == 0 {
				return
			}
			time.Sleep(3 * time.Millisecond)
		}
		t.Fatalf("jobs didn't settle at %s", fake.Now())
	}
	sample := func() (int, uint64) {
		idle()
		// The harness captures every log line for failure messages; that
		// buffer is the test's, not the app's, so it isn't measured.
		w.h.logs.KeepTail(64 << 10)
		for i := 0; i < 3; i++ {
			runtime.GC()
			time.Sleep(20 * time.Millisecond)
		}
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return runtime.NumGoroutine(), ms.HeapInuse
	}
	reads := []string{"/api/v1/overview", "/api/v1/films?sort=added&limit=120", "/api/v1/forecast", "/api/v1/system/status",
		"/api/v1/system/health", "/api/v1/system/summary", "/api/v1/queue", "/api/v1/history?limit=50", "/api/v1/system/backups"}

	var g0 int
	var h0 uint64
	var jobsRun int64
	steps := days * 24 * 12 // 5-minute steps
	for step := 0; step <= steps; step++ {
		if step%(24*12) == 0 {
			g, h := sample()
			day := step / (24 * 12)
			writeHeapProfile(t, day)
			ring := w.h.app.Logs.Ring
			t.Logf("day %d (%s): %d goroutines, heap in use %.1f MB, log ring %d of %d lines, %d scheduled jobs so far", day, fake.Now().Format("Mon 2 Jan 15:04"),
				g, float64(h)/(1<<20), ring.Len(), ring.Cap(), jobsRun)
			if day == 1 {
				g0, h0 = g, h // day 0 still has start-up work in flight
			}
			if day > 1 {
				if g > g0+5 {
					t.Errorf("day %d: %d goroutines, %d after day 1: a leak", day, g, g0)
				}
				if h > h0+h0/2+(16<<20) {
					t.Errorf("day %d: heap in use %.1f MB, %.1f MB after day 1", day, float64(h)/(1<<20), float64(h0)/(1<<20))
				}
			}
			if h > 150<<20 {
				t.Errorf("day %d: heap in use %.1f MB, over 150 MB", day, float64(h)/(1<<20))
			}
		}
		if step == steps {
			break
		}
		fake.Advance(5 * time.Minute)
		w.h.app.Scheduler.RunDue(ctx)
		idle()
		if step%12 == 0 { // the UI, once a simulated hour
			for _, p := range reads {
				if resp := w.c.do("GET", p, nil, nil); resp.StatusCode != http.StatusOK {
					t.Fatalf("GET %s = %d at %s", p, resp.StatusCode, fake.Now())
				}
			}
		}
		jobsRun = countFinished(t, w)
	}
	var list struct{ Items []struct{ Kind string } }
	expect(t, w.c.do("GET", "/api/v1/system/backups", nil, &list), http.StatusOK)
	scheduled := 0
	for _, b := range list.Items {
		if b.Kind == "scheduled" {
			scheduled++
		}
	}
	if scheduled != min(days, 14) {
		t.Errorf("%d scheduled backups after %d days, want %d", scheduled, days, min(days, 14))
	}
	t.Logf("%d simulated days, %d jobs, %d scheduled backups kept", days, jobsRun, scheduled)
}

func countFinished(t *testing.T, w *filmWorld) int64 {
	t.Helper()
	var n int64
	if err := w.h.app.DB.SQL.QueryRow("SELECT count(*) FROM jobs WHERE status IN ('done', 'failed')").Scan(&n); err != nil {
		t.Fatal(fmt.Errorf("count jobs: %w", err))
	}
	return n
}

// writeHeapProfile writes heap-day<N>.pprof under STAYARR_SOAK_PROFILES, if set.
func writeHeapProfile(t *testing.T, day int) {
	t.Helper()
	dir := os.Getenv("STAYARR_SOAK_PROFILES")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, fmt.Sprintf("heap-day%d.pprof", day)))
	if err != nil {
		t.Fatalf("heap profile: %v", err)
	}
	defer func() { _ = f.Close() }()
	if err := pprof.WriteHeapProfile(f); err != nil {
		t.Fatalf("heap profile: %v", err)
	}
}
