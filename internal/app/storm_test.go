package app_test

import (
	"context"
	"net/http"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
)

type stormFull struct {
	ID           int64
	Rule         string
	ItemKind     string
	Status       string
	Title        string
	Body         string
	When         string
	Facts        []struct{ K, V string }
	Primary      struct{ Label, Done, Link string }
	Secondary    struct{ Label, Done string }
	SnoozedUntil int64
	Choice       string
}

func warningsOf(t *testing.T, w *seriesWorld) map[string]stormFull {
	t.Helper()
	var fc struct{ Warnings []stormFull }
	expect(t, w.c.do("GET", "/api/v1/forecast", nil, &fc), http.StatusOK)
	out := map[string]stormFull{}
	for _, x := range fc.Warnings {
		out[x.Rule+":"+x.ItemKind+":"+x.Title] = x
	}
	return out
}

func findRule(m map[string]stormFull, rule string) (stormFull, bool) {
	var best stormFull
	ok := false
	for _, x := range m {
		if x.Rule == rule && (!ok || x.ID < best.ID) { // the lowest id, so repeated looks agree
			best, ok = x, true
		}
	}
	return best, ok
}

func findID(m map[string]stormFull, id int64) stormFull {
	for _, x := range m {
		if x.ID == id {
			return x
		}
	}
	return stormFull{}
}

// TestStormWarningsComplete covers phase 9's storm rules: the disk
// forecast, the indexer coverage gap and availability, with dismiss and
// snooze (DECISION-ENGINE §10).
func TestStormWarningsComplete(t *testing.T) {
	var free atomic.Int64
	free.Store(2 << 40)
	w, ids := forecastWorldWith(t, nil, func(o *app.Options) {
		o.FreeSpace = func(string) (int64, error) { return free.Load(), nil }
	})
	ctx := context.Background()
	if _, ok := findRule(warningsOf(t, w), "disk_floor"); ok {
		t.Fatal("a disk warning with 2 TB free")
	}

	// Disk: 104 GB free and a 100 GB floor. A week of episodes and two
	// films takes it under.
	free.Store(104 << 30)
	w.runJob(t, "storm_warnings")
	disk, ok := findRule(warningsOf(t, w), "disk_floor")
	if !ok {
		t.Fatal("no disk warning at 104 GB free")
	}
	if !strings.Contains(disk.Title, "may run out of room") || !strings.Contains(disk.Body, "below the 100 GB floor") ||
		disk.Primary.Label != "Review large files" || disk.Primary.Link == "" || disk.Status != "open" {
		t.Fatalf("disk warning = %+v", disk)
	}
	// Its fix is a link: there is nothing to apply.
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(disk.ID))+"/fix", map[string]string{"choice": "primary"}, nil), http.StatusConflict)
	// Snooze it a day: it waits, then opens again while the disk is still full.
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(disk.ID))+"/snooze", map[string]int{"days": 2}, nil), http.StatusUnprocessableEntity)
	var sn stormFull
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(disk.ID))+"/snooze", map[string]int{"days": 1}, &sn), http.StatusOK)
	if sn.Status != "snoozed" || sn.SnoozedUntil == 0 || sn.Choice != "snooze" {
		t.Fatalf("snoozed = %+v", sn)
	}
	w.runJob(t, "storm_warnings")
	if x := findID(warningsOf(t, w), disk.ID); x.Status != "snoozed" {
		t.Fatalf("a re-run woke the snooze early: %+v", x)
	}
	w.clock.Advance(25 * time.Hour)
	w.runJob(t, "storm_warnings")
	if x := findID(warningsOf(t, w), disk.ID); x.Status != "open" {
		t.Fatalf("after the snooze = %+v", x)
	}
	// Room again: it clears on its own.
	free.Store(2 << 40)
	w.runJob(t, "storm_warnings")
	if x, ok := findRule(warningsOf(t, w), "disk_floor"); ok {
		t.Fatalf("still warned with 2 TB free: %+v", x)
	}

	// Indexer coverage: with the only indexer switched off, nothing can
	// search for the series and films due this week.
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, "UPDATE indexers SET enabled = 0"); err != nil {
		t.Fatal(err)
	}
	w.runJob(t, "storm_warnings")
	ws := warningsOf(t, w)
	gap, ok := ws["indexer_gap:lane:No indexer can search for series"]
	if !ok {
		t.Fatalf("no coverage warning: %v", ws)
	}
	if !strings.Contains(gap.Body, "Lighthouse (switched off)") || gap.Primary.Link != "/indexers" {
		t.Fatalf("gap = %+v", gap)
	}
	var dis stormFull
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(gap.ID))+"/dismiss", nil, &dis), http.StatusOK)
	if dis.Status != "dismissed" || dis.Choice != "dismiss" {
		t.Fatalf("dismissed = %+v", dis)
	}
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(gap.ID))+"/dismiss", nil, nil), http.StatusConflict)
	w.runJob(t, "storm_warnings")
	if x := warningsOf(t, w)["indexer_gap:lane:No indexer can search for series"]; x.Status != "dismissed" {
		t.Fatalf("a dismissal didn't stick: %+v", x)
	}
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(gap.ID))+"/undo", nil, &dis), http.StatusOK)
	if dis.Status != "open" {
		t.Fatalf("undo = %+v", dis)
	}
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, "UPDATE indexers SET enabled = 1"); err != nil {
		t.Fatal(err)
	}
	w.runJob(t, "storm_warnings")
	if x, ok := findRule(warningsOf(t, w), "indexer_gap"); ok {
		t.Fatalf("still warned with the indexer back: %+v", x)
	}

	// Availability: Fathom with a cinema date and no home release date
	// waits for an estimate 90 days on.
	today := w.clock.Now().In(london(t))
	cinema := today.AddDate(0, 0, -10).Format("2006-01-02")
	id := int64(ids["Fathom"])
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, `UPDATE films SET cinema_release = ?, digital_release = '', physical_release = '',
		minimum_availability = 'released', tmdb_status = 'In Production', available_at = 0 WHERE id = ?`, cinema, id); err != nil {
		t.Fatal(err)
	}
	w.runJob(t, "storm_warnings")
	av, ok := warningsOf(t, w)["availability:film:Fathom"]
	if !ok {
		t.Fatalf("no availability warning: %v", warningsOf(t, w))
	}
	if !strings.Contains(av.Body, "90 days after cinemas") || av.Primary.Label != "Search from the cinema release" {
		t.Fatalf("availability = %+v", av)
	}
	var fixed stormFull
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(av.ID))+"/fix", map[string]string{"choice": "primary"}, &fixed), http.StatusOK)
	var film map[string]any
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(float64(id)), nil, &film), http.StatusOK)
	if film["minimumAvailability"] != "inCinemas" || fixed.Status != "fixed" {
		t.Fatalf("after the fix: film %v, warning %+v", film["minimumAvailability"], fixed)
	}
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(av.ID))+"/undo", nil, nil), http.StatusOK)
	expect(t, w.c.do("GET", "/api/v1/films/"+jsonNum(float64(id)), nil, &film), http.StatusOK)
	if film["minimumAvailability"] != "released" {
		t.Fatalf("undo left %v", film["minimumAvailability"])
	}
}

// TestStormRunSeesChangesMadeWhileItRuns: the job queue folds a new
// storm_warnings job into one already running, and that run may have read
// the library before the change. Here Fathom is switched to the 4K profile
// in the middle of an evaluation (after the day-one 4K rule has looked at
// it): the run evaluates again before it finishes, so the warning is there
// when it is done (it went missing in CI under -race before this).
func TestStormRunSeesChangesMadeWhileItRuns(t *testing.T) {
	var arm atomic.Bool
	var edit atomic.Pointer[func()]
	w, ids := forecastWorldWith(t, nil, func(o *app.Options) {
		o.FreeSpace = func(string) (int64, error) {
			// Only the storm rules' disk forecast, not health or downloads.
			if strings.Contains(string(debug.Stack()), "ruleDiskFloor") && arm.CompareAndSwap(true, false) {
				(*edit.Load())()
			}
			return 2 << 40, nil
		}
	})
	if _, ok := warningsOf(t, w)["uhd_day_one:film:Fathom"]; ok {
		t.Fatal("Fathom (HD-1080p) already has a 4K warning")
	}
	fn := func() {
		in := map[string]any{"monitored": true, "profileId": w.profiles["UHD-2160p"], "minimumAvailability": "released"}
		expect(t, w.c.do("PUT", "/api/v1/films/"+jsonNum(ids["Fathom"]), in, nil), http.StatusOK)
	}
	edit.Store(&fn)
	arm.Store(true)
	w.runJob(t, "storm_warnings")
	if arm.Load() {
		t.Fatal("the edit didn't happen inside the evaluation")
	}
	if _, ok := warningsOf(t, w)["uhd_day_one:film:Fathom"]; !ok {
		t.Fatalf("no 4K warning for Fathom after the run: %v", keys(warningsOf(t, w)))
	}
}

func keys(m map[string]stormFull) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
