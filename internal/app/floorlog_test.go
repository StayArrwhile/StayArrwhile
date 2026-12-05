package app_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
)

// A grab the free-space floor refuses said so only on its title's page:
// the log had nothing while every grab for a root folder was refused (CI's
// browser tests, on a runner with less free space than the 100 GB floor,
// grabbed nothing and logged nothing about why). A root folder that goes
// below the floor is now a warning in the log, once, and an info line when
// it's back above. System health reads free space as grabs do, so the
// three agree.
func TestARootFolderBelowTheFloorIsLogged(t *testing.T) {
	t.Parallel()
	var free atomic.Int64
	free.Store(500 << 30)
	w := newFilmWorld(t, nil, func(o *app.Options) {
		o.FreeSpace = func(string) (int64, error) { return free.Load(), nil }
	})
	ctx := t.Context()
	const below, above = "a root folder is below the free-space floor", "a root folder is above the free-space floor again"
	count := func(msg string) int { return strings.Count(w.h.logs.String(), msg) }
	probe := func() {
		t.Helper()
		w.h.app.Health.RunProbes(ctx) // the health_checks job's work
	}
	lowHealth := func() bool {
		var checks []struct{ ID, Title, Tone string }
		expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
		for _, c := range checks {
			if strings.HasPrefix(c.ID, "root-") && strings.Contains(c.Title, "below the free-space floor") {
				return true
			}
		}
		return false
	}

	probe()
	if n := count(below); n != 0 || lowHealth() {
		t.Fatalf("500 GB free: %d warnings, health low %v; want none", n, lowHealth())
	}
	// 50 GB free under a 100 GB floor: each of the three root folders is
	// below it, said once, however often it's probed.
	free.Store(50 << 30)
	probe()
	probe()
	if n := count(below); n != 3 || !lowHealth() {
		t.Fatalf("50 GB free: %d warnings (want one per root folder, 3), health low %v\n%s", n, lowHealth(), filterLogs(w.h.logs))
	}
	if !strings.Contains(w.h.logs.String(), `"level":"WARN","msg":"`+below) {
		t.Errorf("the floor isn't logged as a warning:\n%s", filterLogs(w.h.logs))
	}
	free.Store(500 << 30)
	probe()
	if n := count(above); n != 3 || lowHealth() {
		t.Fatalf("back to 500 GB: %d lines saying so (want 3), health low %v", n, lowHealth())
	}
}
