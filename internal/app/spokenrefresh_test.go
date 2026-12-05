package app_test

import (
	"context"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestAnUpgradeRefreshesSpokenLanguagesOnce is item 181a (174's gap):
// titles from before v0.4.4 have no spoken languages until a refresh, and
// until then an English profile takes untagged releases of a film really
// in another language; the audio check holds each, and in Automatic it is
// blocklisted and searched again, a download each time. So an upgraded
// library has its metadata refreshed once, right away, rather than at the
// nightly refresh (migration 00036 marks it due); and only once. A new
// install, never marked, queues nothing.
func TestAnUpgradeRefreshesSpokenLanguagesOnce(t *testing.T) {
	ctx := context.Background()
	w := newFilmWorld(t, nil, nil)
	t.Parallel()
	a := w.h.app
	refreshes := func() int {
		t.Helper()
		var n int
		if err := a.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE kind = 'refresh_metadata'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := refreshes(); n != 0 {
		t.Fatalf("a new install queued %d metadata refreshes", n)
	}

	// As the upgrade leaves it: a film with no spoken languages, and the
	// refresh marked due by migration 00036.
	id := w.addFilm(t, testfakes.TidehouseID)
	if _, err := a.DB.SQL.ExecContext(ctx, `UPDATE films SET spoken_languages_json = '' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if err := a.Settings.SaveJSON(ctx, app.SpokenRefreshDueKey, true); err != nil {
		t.Fatal(err)
	}
	a.QueueSpokenRefreshOnce(ctx)
	if n := refreshes(); n != 1 {
		t.Fatalf("after the upgrade, %d metadata refreshes queued; want 1", n)
	}
	// The next start, once that refresh has run (the queue would join a
	// second one to it while it waits), and with the film unfilled, as if
	// TMDB hadn't answered.
	waitFor(t, "the refresh to run", 15*time.Second, func() bool {
		var n int
		_ = a.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM jobs WHERE kind = 'refresh_metadata' AND status IN ('queued', 'running')`).Scan(&n)
		return n == 0
	})
	if _, err := a.DB.SQL.ExecContext(ctx, `UPDATE films SET spoken_languages_json = '' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	a.QueueSpokenRefreshOnce(ctx)
	if n := refreshes(); n != 1 {
		t.Fatalf("queued again on the next start: %d", n)
	}
}
