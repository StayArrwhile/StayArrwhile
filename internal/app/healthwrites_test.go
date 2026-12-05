package app_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/clock"
)

// TestHealthChecksWriteNoTestFiles is field notes item 61: the owner's NAS
// bin held 12,384 empty "stayarrwhile-write-test-*" and "link-test" files,
// because every 5-minute health check wrote and deleted test files in each
// root folder and the recycle bin, and over SMB each delete goes to the
// NAS's bin. Saving tests the folders; after that, 24 hours of health
// checks (fake clock), page loads and compat rootfolder answers create no
// test file at all.
func TestHealthChecksWriteNoTestFiles(t *testing.T) {
	fake := clock.NewFake(time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC))
	w := newFilmWorld(t, nil, func(o *app.Options) {
		o.Clock = fake
		o.ScheduleFirstRun = time.Minute // as installed: health checks every 5 minutes
	})
	ctx := context.Background()
	a := w.h.app
	key := apiKey(t, w.c)
	tool := w.h.client()
	tool.key = key

	if a.Folders.Created() == 0 {
		t.Fatal("saving the root folders and the bin should have tested them")
	}
	// No free-space floor: this is about write tests, and the temp folders'
	// disk may have less free than the default 100 GB (CI's hosted runners
	// have about 20, and the roots check then says "0 of 3 writable with
	// room", F35).
	var mm map[string]any
	expect(t, w.c.do("GET", "/api/v1/settings/media-management", nil, &mm), http.StatusOK)
	s := mm["settings"].(map[string]any)
	s["freeSpaceFloorGb"] = 0
	expect(t, w.c.do("PUT", "/api/v1/settings/media-management", s, nil), http.StatusOK)
	start := a.Folders.Created()
	for step := 0; step < 24*12; step++ {
		fake.Advance(5 * time.Minute)
		a.Health.RunProbes(ctx) // the health_checks job's work
		if step%12 != 0 {
			continue
		}
		a.Scheduler.RunDue(ctx) // the rest of the schedule (disk scan included), hourly
		deadline := time.Now().Add(time.Minute)
		for {
			act, err := a.Jobs.Active(ctx)
			if err == nil && len(act) == 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("jobs didn't settle at %s", fake.Now())
			}
			time.Sleep(2 * time.Millisecond)
		}
		// The pages and a request app, once an hour.
		for _, p := range []string{"/api/v1/root-folders", "/api/v1/setup/paths", "/api/v1/system/health"} {
			expect(t, w.c.do("GET", p, nil, nil), http.StatusOK)
		}
		for _, p := range []string{"/api/v3/rootfolder", "/api/v3/diskspace"} {
			expect(t, tool.do("GET", p, nil, nil), http.StatusOK)
		}
	}
	if !a.Health.ProbedAt().Equal(fake.Now()) {
		t.Fatalf("the last health check ran at %s, want %s", a.Health.ProbedAt(), fake.Now())
	}
	if got := a.Folders.Created() - start; got != 0 {
		t.Fatalf("24 hours of health checks created %d test files, want 0", got)
	}
	// And none is lying about on disk.
	_ = filepath.WalkDir(w.media, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), "stayarrwhile-") {
			t.Errorf("test file left behind: %s", p)
		}
		return nil
	})

	// Health still says the folders are fine, with hard links known.
	var h []struct{ ID, Detail string }
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &h), http.StatusOK)
	found := false
	for _, c := range h {
		if c.ID == "roots" {
			found = true
			if !strings.Contains(c.Detail, "writable") || !strings.Contains(c.Detail, "hardlinks OK") {
				t.Fatalf("roots check = %q", c.Detail)
			}
		}
	}
	if !found {
		t.Fatalf("no roots check in %+v", h)
	}
}
