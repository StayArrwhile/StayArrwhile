package app_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/events"
)

// stormEvents takes the storm.warning events published so far.
func stormEvents(sub *events.Subscription) []events.Event {
	var out []events.Event
	for {
		select {
		case e := <-sub.C:
			out = append(out, e)
		default:
			return out
		}
	}
}

// Field notes item 134, R10-3: a snoozed warning told the owner again
// when its snooze ended, though its problem had gone meanwhile.
func TestASnoozedWarningWhoseProblemWentStaysQuiet(t *testing.T) {
	var free atomic.Int64
	free.Store(104 << 30)
	w, _ := forecastWorldWith(t, nil, func(o *app.Options) { o.FreeSpace = func(string) (int64, error) { return free.Load(), nil } })
	sub := w.h.app.Bus.Subscribe(256, func(e events.Event) bool { return e.Type == "storm.warning" })
	defer sub.Close()
	w.runJob(t, "storm_warnings")
	disk, ok := findRule(warningsOf(t, w), "disk_floor")
	if !ok {
		t.Fatal("no disk warning to snooze")
	}
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(disk.ID))+"/snooze", map[string]int{"days": 1}, nil), http.StatusOK)
	free.Store(2 << 40) // the disk has room again
	w.runJob(t, "storm_warnings")
	stormEvents(sub)
	w.clock.Advance(25 * time.Hour)
	w.runJob(t, "storm_warnings")
	if evs := stormEvents(sub); len(evs) > 0 {
		t.Errorf("a snoozed warning whose problem had gone was published when the snooze ended: %v", evs)
	}
}

// Field notes item 134, R10-4: a warning put away for good never cleared,
// so the same problem coming back within the week stayed silent.
func TestADismissedWarningClearsAndComesBackWithItsProblem(t *testing.T) {
	w, _ := forecastWorldWith(t, nil, nil)
	ctx := context.Background()
	sub := w.h.app.Bus.Subscribe(256, func(e events.Event) bool { return e.Type == "storm.warning" })
	defer sub.Close()
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, "UPDATE indexers SET enabled = 0"); err != nil {
		t.Fatal(err)
	}
	w.runJob(t, "storm_warnings")
	gap, ok := findRule(warningsOf(t, w), "indexer_gap")
	if !ok {
		t.Fatal("no indexer warning to dismiss")
	}
	expect(t, w.c.do("POST", "/api/v1/forecast/warnings/"+jsonNum(float64(gap.ID))+"/dismiss", nil, nil), http.StatusOK)
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, "UPDATE indexers SET enabled = 1"); err != nil {
		t.Fatal(err)
	}
	w.runJob(t, "storm_warnings")
	w.clock.Advance(4 * 24 * time.Hour)
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, "UPDATE indexers SET enabled = 0"); err != nil {
		t.Fatal(err)
	}
	stormEvents(sub)
	w.runJob(t, "storm_warnings")
	got := false
	for _, e := range stormEvents(sub) {
		b, _ := json.Marshal(e.Data)
		var d struct{ ID int64 }
		_ = json.Unmarshal(b, &d)
		got = got || d.ID == gap.ID
	}
	if !got {
		t.Errorf("the indexers failed again 4 days later, but the warning stayed dismissed and nothing was published")
	}
}
