package app_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	dbgen "github.com/stayarrwhile/stayarrwhile/internal/db/gen"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestNoPassWaitsOutAMove: a move holds every album of its artist at once,
// and a series' one turn for all its episodes. A pass over many albums or
// held releases waited a search's 30 s for each in turn, so it stalled
// for the whole move: the upgrade search, an artist's "Search missing",
// the release-day search, "Search all wanted", an RSS sync's music and the
// held releases coming due. The class: every such pass, run while every
// album's turn and the series' turn are taken (as moves take them), with
// the search's own 30 s wait left as it is, so a wait shows. Each leaves
// its busy titles for the next pass at once, and the held releases of a
// busy title are kept for it, not dropped.
func TestNoPassWaitsOutAMove(t *testing.T) {
	t.Parallel()
	w, saltmarsh, harbour := newHarbourWorld(t)
	ctx := context.Background()
	db := w.h.app.DB.SQL
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Harbour Lights, on disk in 16-bit FLAC, is below a 24-bit profile's cutoff.
	exec(`UPDATE artists SET profile_id = (SELECT id FROM quality_profiles WHERE name = 'Lossless 24-bit') WHERE id = ?`, int64(saltmarsh))
	// The Northern Arc's albums are wanted, and Nightswimmer is out today.
	arc := w.addArtist(t, testfakes.ArtistMBID(1), map[string]any{"monitor": "all", "search": false, "name": "The Northern Arc"})
	arcID := int64(arc["id"].(float64))
	albums := albumsByTitle(w.waitArtistReady(t, float64(arcID), 30*time.Second))
	exec(`UPDATE albums SET release_at = ?, release_searched_at = 0 WHERE id = ?`,
		w.clock.Now().Add(-time.Hour).UnixMilli(), int64(albums["Nightswimmer"]["id"].(float64)))
	// Undertow has two episodes with releases held by a delay profile, now due.
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	undertow := int64(sr["id"].(float64))
	var eps []int64
	rows, err := db.QueryContext(ctx, `SELECT id FROM episodes WHERE series_id = ? ORDER BY id LIMIT 2`, undertow)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		eps = append(eps, id)
	}
	_ = rows.Close()
	held := []struct {
		kind string
		id   int64
	}{{"album", int64(harbour)}, {"episode", eps[0]}, {"episode", eps[1]}}
	for _, h := range held {
		if err := w.h.app.DB.Q.UpsertPending(ctx, dbgen.UpsertPendingParams{ItemKind: h.kind, ItemID: h.id, Title: "Held " + h.kind,
			CandidateJson: `{"title":"Held"}`, PendingUntil: w.clock.Now().Add(-time.Minute).UnixMilli(), AddedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}

	// Searched before this point counts for nothing below.
	exec(`UPDATE albums SET last_search_at = 0`)

	// The moves: every album's turn and the series', held here, while each
	// pass runs on its own goroutine as its job does.
	var unlocks []func()
	var ids []int64
	if err := func() error {
		rows, err := db.QueryContext(ctx, `SELECT id FROM albums ORDER BY id`) // turns in order, as a move takes them
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}(); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		unlocks = append(unlocks, w.h.app.Items.Lock("album", id))
	}
	unlocks = append(unlocks, w.h.app.Items.Lock("series", undertow))
	release := func() {
		for _, u := range unlocks {
			u()
		}
		unlocks = nil
	}
	t.Cleanup(release) // before the app stops, if a pass got stuck

	a := w.h.app.Acquire
	quick := func(what string, pass func() error) {
		t.Helper()
		done := make(chan error, 1)
		go func() { done <- pass() }()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("%s: %v", what, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s waited for a title being moved", what)
		}
	}
	quick("the upgrade search", func() error {
		checked, _, err := a.UpgradeAlbums(ctx, 50)
		if err == nil && checked == 0 {
			t.Error("the upgrade search found no album below its cutoff to look at")
		}
		return err
	})
	quick("the missing search", func() error {
		_, _, err := a.MissingAlbums(ctx, 50)
		return err
	})
	quick("an artist's Search missing", func() error {
		_, _, err := a.SearchArtist(ctx, arcID)
		return err
	})
	quick("the release-day search", func() error {
		searched, _, err := a.ReleaseDaySearch(ctx)
		if err == nil && !slices.Contains(searched, "Nightswimmer") {
			t.Errorf("the release-day search looked at %v, want Nightswimmer", searched)
		}
		return err
	})
	quick("an RSS sync", func() error {
		out, err := a.RSS(ctx)
		if err == nil && out.Matched == 0 {
			t.Error("the RSS sync matched no release to a held album")
		}
		return err
	})
	quick("the held releases coming due", func() error {
		_, err := a.ProcessPending(ctx)
		return err
	})
	// "Search all wanted" runs as a job; waitJob gives it 30 s for all of them.
	var job map[string]any
	expect(t, w.c.do("POST", "/api/v1/search/wanted", map[string]any{"kind": "album", "ids": ids}, &job), http.StatusAccepted)
	waitJob(t, w.c, job)

	// Nothing was searched or decided while busy, and the held releases wait.
	var searched int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM albums WHERE COALESCE(last_search_at, 0) > 0`).Scan(&searched); err != nil {
		t.Fatal(err)
	}
	if searched != 0 {
		t.Errorf("%d albums being moved were searched", searched)
	}
	for _, h := range held {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pending_releases WHERE item_kind = ? AND item_id = ?`, h.kind, h.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("the held release for %s %d was dropped while its title was busy", h.kind, h.id)
		}
	}
	release()
}
