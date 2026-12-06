package app_test

// What has the files checked against their profile again.

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// Every bulk change (a monitor toggle too) queued a pass over every file in
// the library. Only a move to another profile has the files checked again
// now, and it is queued with the change itself.
func TestOnlyABulkProfileChangeChecksTheFilesAgain(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	seedFilms(t, w.h, 5)
	ctx := context.Background()
	passes := func() int {
		t.Helper()
		var n int
		if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE kind = 'rescore_files'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := passes()
	all := int64s(t, w.h.app.DB, `SELECT id FROM films`)
	w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": all, "change": map[string]any{"action": "monitored", "monitored": false}}, http.StatusOK)
	// The change's event is handled beside the request: give it the time it
	// took to queue a pass before (a few milliseconds).
	for end := time.Now().Add(300 * time.Millisecond); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if n := passes(); n != before {
			t.Fatalf("a bulk monitor change queued a pass over every file (%d, then %d)", before, n)
		}
	}
	var other int64
	if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT id FROM quality_profiles WHERE kind <> 'music' AND id <> 1 ORDER BY id LIMIT 1`).Scan(&other); err != nil {
		t.Fatal(err)
	}
	done := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": all, "change": map[string]any{"action": "profile", "profileId": other}}, http.StatusOK)
	if !done.Done || done.Changes == 0 {
		t.Fatalf("setup: the profile change: %+v", done)
	}
	if n := passes(); n == before {
		t.Fatal("films moved to another profile aren't checked against it")
	}
}
