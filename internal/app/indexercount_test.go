package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
)

// Item 165 (item 118's class): Home read "2 of 6" over "● All 6
// answering", because the summary, the weekly digest and System health each
// counted their own set of states. With one indexer in each state the
// server can produce here, all three say the same: the switched-on ones
// that answer (healthy, slow, failing, resting for a rate limit) of the
// switched-on total, the switched-off one apart; and the summary's up,
// resting and failing add up to that total. (The states and reasons the
// server can produce are placed in testdata/indexers/answering.json, which
// indexers' and the web's tests read.)
func TestEveryPlaceCountsIndexersAlike(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	ctx := context.Background()
	now := time.Now()
	add := func(name string, enabled bool) int64 {
		t.Helper()
		var ix map[string]any
		expect(t, w.c.do("POST", "/api/v1/indexers", map[string]any{"name": name, "kind": "torznab", "url": w.torznab.URL, "apiKey": "ixkey-torznab",
			"enabled": enabled, "enableRss": true, "enableSearch": true, "categories": []int{2000}}, &ix), http.StatusCreated)
		return int64(ix["id"].(float64))
	}
	status := func(id int64, p dbgen.UpsertIndexerStatusParams, reason string, errAt, okAt int64) {
		t.Helper()
		p.IndexerID, p.UpdatedAt = id, 1
		if err := w.h.app.DB.Q.UpsertIndexerStatus(ctx, p); err != nil {
			t.Fatal(err)
		}
		if _, err := w.h.app.DB.SQL.Exec(`UPDATE indexer_status SET reason = ?, last_error_at = ?, last_ok_at = ? WHERE indexer_id = ?`,
			reason, errAt, okAt, id); err != nil {
			t.Fatal(err)
		}
	}
	later := now.Add(10 * 365 * 24 * time.Hour).UnixMilli()
	// Lighthouse, the world's own, is healthy.
	status(add("Slow", true), dbgen.UpsertIndexerStatusParams{AvgMs: 9000}, "", 0, 0)
	status(add("Failing", true), dbgen.UpsertIndexerStatusParams{FailureCount: 1, LastError: "timed out"}, "error", now.UnixMilli(), 0)
	status(add("Asked to slow", true), dbgen.UpsertIndexerStatusParams{DisabledUntil: later, FailureCount: 1}, "rate_limited", now.UnixMilli(), 0)
	status(add("Resting", true), dbgen.UpsertIndexerStatusParams{DisabledUntil: later, FailureCount: 3, LastError: "didn't answer"}, "error", now.UnixMilli(), 0)
	status(add("Signed out", true), dbgen.UpsertIndexerStatusParams{FailureCount: 1, LastError: "login refused"}, "login", now.UnixMilli(), 0)
	add("Off", false)

	var list []struct {
		Name   string
		Status struct{ State string }
	}
	expect(t, w.c.do("GET", "/api/v1/indexers", nil, &list), http.StatusOK)
	states := map[string]bool{}
	for _, ix := range list {
		states[ix.Status.State] = true
	}
	for _, s := range []string{"healthy", "slow", "failing", "backoff", "needs_you", "disabled"} {
		if !states[s] {
			t.Fatalf("no indexer in state %s here: %+v", s, list)
		}
	}

	// 7 indexers, 6 switched on: 4 answer, 1 rests, 1 waits on the owner.
	var sum struct {
		Counts struct {
			IndexersUp, IndexersTotal, IndexersResting, IndexersFailing, IndexersOff int
		}
	}
	expect(t, w.c.do("GET", "/api/v1/system/summary", nil, &sum), http.StatusOK)
	c := sum.Counts
	if c.IndexersUp != 4 || c.IndexersTotal != 6 || c.IndexersResting != 1 || c.IndexersFailing != 1 || c.IndexersOff != 1 {
		t.Errorf("summary: %+v, want 4 up, 1 resting, 1 failing of 6, 1 off", c)
	}
	if c.IndexersUp+c.IndexersResting+c.IndexersFailing != c.IndexersTotal {
		t.Errorf("summary's counts don't add up: %+v", c)
	}

	var checks []struct{ ID, State, Detail string }
	expect(t, w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	var row string
	for _, ch := range checks {
		if ch.ID == "indexers" {
			row = ch.State + " · " + ch.Detail
		}
	}
	if !strings.Contains(row, fmt.Sprintf("%d of %d answering", c.IndexersUp, c.IndexersTotal)) || !strings.Contains(row, "Off switched off") {
		t.Errorf("System health: %q, want %d of %d answering, Off switched off", row, c.IndexersUp, c.IndexersTotal)
	}

	// The digest's Disk and health part, switched on.
	st, err := w.h.app.Notify.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st.Digest.Sys = true
	if _, err := w.h.app.Notify.Save(ctx, st); err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	expect(t, w.c.do("GET", "/api/v1/notifications/digest", nil, &d), http.StatusOK)
	text, _ := d["text"].(string)
	if want := fmt.Sprintf("Indexers %d of %d answering · 1 switched off", c.IndexersUp, c.IndexersTotal); !strings.Contains(text, want) {
		t.Errorf("digest lacks %q:\n%s", want, text)
	}
}
