package app_test

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/quality"
)

// F29 (v0.4.1): select many titles and change them together.

type bulkResult struct {
	Kind, Action         string
	Count, Changes, More int
	Skipped              []struct {
		Reason string
		Count  int
	}
	Sample             []string
	Question, Detail   string
	Cost, ConfirmLabel string
	TypeToConfirm      string
	Size               int64
	Done               bool
	Summary, UndoToken string
	UndoUntil, JobID   int64
}

func (w *filmWorld) bulk(t *testing.T, path string, body map[string]any, want int) bulkResult {
	t.Helper()
	var out bulkResult
	expect(t, w.c.do("POST", path, body, &out), want)
	return out
}

func profileCounts(t *testing.T, w *filmWorld) map[int64]int {
	t.Helper()
	rows, err := w.h.app.DB.SQL.QueryContext(context.Background(), `SELECT profile_id, count(*) FROM films GROUP BY profile_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			t.Fatal(err)
		}
		out[id] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestBulkProfileChangeAsksThenUndoes: the plan says what will happen in
// words (with the titles already there skipped), changes nothing; the
// change is one transaction with a History line per title and one
// Activity line; Undo puts it back, once, within a few minutes.
func TestBulkProfileChangeAsksThenUndoes(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	seedFilms(t, w.h, 30)
	ctx := context.Background()
	var from, to string
	var hd int64
	if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT name FROM quality_profiles WHERE id = 1`).Scan(&from); err != nil {
		t.Fatal(err)
	}
	// The fixture's films are on profile 1: move them to another one.
	if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT id, name FROM quality_profiles WHERE kind <> 'music' AND id <> 1 ORDER BY id LIMIT 1`).Scan(&hd, &to); err != nil {
		t.Fatal(err)
	}
	// Three are on the target already: a mixed selection.
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, `UPDATE films SET profile_id = ? WHERE id IN (SELECT id FROM films ORDER BY id LIMIT 3)`, hd); err != nil {
		t.Fatal(err)
	}
	all := int64s(t, w.h.app.DB, `SELECT id FROM films`)
	change := map[string]any{"action": "profile", "profileId": hd}

	plan := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": all, "change": change, "dryRun": true}, http.StatusOK)
	if plan.Done || plan.Count != 30 || plan.Changes != 27 || len(plan.Skipped) != 1 || plan.Skipped[0].Reason != "already on "+to || plan.Skipped[0].Count != 3 {
		t.Fatalf("plan: %+v", plan)
	}
	if plan.Question != "Move 27 films from "+from+" to "+to+"?" || plan.ConfirmLabel != "Move 27 films" || len(plan.Sample) != 5 || plan.More != 22 ||
		!strings.Contains(plan.Detail, "checks them against "+to) || plan.TypeToConfirm != "" {
		t.Fatalf("plan words: %+v", plan)
	}
	// The cutoff is said in plain words ("1080p Blu-ray"), never as a quality's raw name.
	dest, err := w.h.app.Profiles.Get(ctx, hd)
	if err != nil {
		t.Fatal(err)
	}
	if cut := quality.Words(dest.CutoffName()); cut == "" || !strings.Contains(plan.Detail, "films below its cutoff ("+cut+") go first") {
		t.Fatalf("plan detail %q: want the cutoff %q in words", plan.Detail, cut)
	}
	if c := profileCounts(t, w); c[hd] != 3 {
		t.Fatalf("the dry run changed something: %v", c)
	}

	done := w.bulk(t, "/api/v1/films/bulk", map[string]any{"ids": all, "change": change}, http.StatusOK)
	if !done.Done || done.Changes != 27 || done.Summary != "Moved 27 films to "+to+" · 3 already on "+to || done.UndoToken == "" || done.JobID == 0 {
		t.Fatalf("done: %+v", done)
	}
	if c := profileCounts(t, w); c[hd] != 30 {
		t.Fatalf("after the change: %v", c)
	}
	var n int
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM history WHERE event = 'changed' AND item_kind = 'film' AND json_extract(data_json, '$.to') = ?`, to).Scan(&n)
	if n != 27 {
		t.Errorf("%d History lines, want one per changed film (27)", n)
	}
	job := waitJob(t, w.c, map[string]any{"id": float64(done.JobID)})
	if msg, _ := job["message"].(string); !strings.HasPrefix(msg, "Moved 27 films to "+to) || job["kind"] != "bulk_change" {
		t.Errorf("the Activity line: %v · %v", job["kind"], job["message"])
	}

	undone := w.bulk(t, "/api/v1/bulk/undo", map[string]any{"token": done.UndoToken}, http.StatusOK)
	if undone.Changes != 27 || !strings.HasPrefix(undone.Summary, "Undone: Moved 27 films") {
		t.Fatalf("undo: %+v", undone)
	}
	if c := profileCounts(t, w); c[hd] != 3 || c[1] != 27 {
		t.Fatalf("after Undo: %v", c)
	}
	w.bulk(t, "/api/v1/bulk/undo", map[string]any{"token": done.UndoToken}, http.StatusGone)
}

// TestBulkSelectAllByFilter: "Select all N" takes every film the grid's
// filters match, not only those on screen.
func TestBulkSelectAllByFilter(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	seedFilms(t, w.h, 300)
	var page struct{ Total int }
	expect(t, w.c.do("GET", "/api/v1/films?genre=Comedy&limit=20", nil, &page), http.StatusOK)
	plan := w.bulk(t, "/api/v1/films/bulk", map[string]any{"filter": map[string]any{"genre": "Comedy"},
		"change": map[string]any{"action": "monitored", "monitored": false}, "dryRun": true}, http.StatusOK)
	if page.Total == 0 || plan.Count != page.Total || plan.Changes != page.Total || plan.Question != "Stop monitoring "+itoa(page.Total)+" films?" {
		t.Fatalf("grid total %d, plan %+v", page.Total, plan)
	}
}

func itoa(n int) string { return jsonNum(float64(n)) }

// TestBulkDeleteAsksForTheCount: removing titles and their files says the
// size and needs the count typed; without it nothing happens.
func TestBulkDeleteAsksForTheCount(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	seedFilms(t, w.h, 9) // three of them have files (8, 11 and 14 GiB)
	ctx := context.Background()
	all := int64s(t, w.h.app.DB, `SELECT id FROM films`)
	body := map[string]any{"ids": all, "change": map[string]any{"action": "delete", "deleteFiles": true}, "dryRun": true}
	plan := w.bulk(t, "/api/v1/films/bulk", body, http.StatusOK)
	if plan.TypeToConfirm != "9" || plan.Size != 33<<30 || !strings.Contains(plan.Cost, "33.0 GB") || plan.ConfirmLabel != "Remove 9 films and their files" {
		t.Fatalf("plan: %+v", plan)
	}
	delete(body, "dryRun")
	resp := w.c.do("POST", "/api/v1/films/bulk", body, nil)
	if b, _ := lastBody.Load().(string); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(b, "type 9 to go ahead") {
		t.Fatalf("without the count: %d %s", resp.StatusCode, b)
	}
	var n int
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM films`).Scan(&n)
	if n != 9 {
		t.Fatalf("%d films left after a refused delete", n)
	}
	// Removing from the library alone keeps files and asks nothing typed.
	keep := map[string]any{"ids": all[:2], "change": map[string]any{"action": "delete"}}
	done := w.bulk(t, "/api/v1/films/bulk", keep, http.StatusOK)
	if done.TypeToConfirm != "" || done.JobID == 0 || done.Summary != "Removing 2 films" {
		t.Fatalf("delete, files kept: %+v", done)
	}
	job := waitJob(t, w.c, map[string]any{"id": float64(done.JobID)})
	if msg, _ := job["message"].(string); msg != "Removing 2 films · 2 removed" {
		t.Errorf("job: %q", msg)
	}
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM films`).Scan(&n)
	if n != 7 {
		t.Fatalf("%d films left, want 7", n)
	}
}

// TestBulkTenThousandFilms: planning and making a profile change for 10,000
// films stays quick (F29's test), in one transaction.
func TestBulkTenThousandFilms(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds 10,000 films")
	}
	w := newFilmWorld(t, nil, nil)
	n := 10_000 / raceShrink
	seedFilms(t, w.h, n)
	// Asserted in CI's budgets stage only (budgets_test.go).
	planLimit, apply := budget(300*time.Millisecond), budget(3*time.Second)
	body := map[string]any{"filter": map[string]any{}, "change": map[string]any{"action": "profile", "profileId": 2}, "dryRun": true}
	var ds []time.Duration
	for i := 0; i < 7; i++ {
		start := time.Now()
		plan := w.bulk(t, "/api/v1/films/bulk", body, http.StatusOK)
		ds = append(ds, time.Since(start))
		if plan.Count != n {
			t.Fatalf("plan: %d", plan.Count)
		}
	}
	sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
	t.Logf("%d-film plan: median %s, worst %s", n, ds[3].Round(time.Millisecond), ds[6].Round(time.Millisecond))
	overBudget(t, ds[3], planLimit, "planning %d films: median", n)
	delete(body, "dryRun")
	start := time.Now()
	done := w.bulk(t, "/api/v1/films/bulk", body, http.StatusOK)
	took := time.Since(start)
	t.Logf("%d-film change: %s", n, took.Round(time.Millisecond))
	if done.Changes != n {
		t.Fatalf("done: %+v", done)
	}
	overBudget(t, took, apply, "changing %d films", n)
}

// TestBulkSeriesArtistsAndSubtitles: series and artists change by id or by
// their profile ("Move titles…"); subtitle profiles are for films and
// series only; a subtitle change can be undone.
func TestBulkSeriesArtistsAndSubtitles(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	seedMixed(t, w.h, 6, 4, 4, 1)
	ctx := context.Background()
	var musicProfile int64
	if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT id FROM quality_profiles WHERE kind = 'music' ORDER BY id LIMIT 1`).Scan(&musicProfile); err != nil {
		t.Fatal(err)
	}
	// Every series on profile 1, off.
	off := w.bulk(t, "/api/v1/series/bulk", map[string]any{"filter": map[string]any{"profileId": 1},
		"change": map[string]any{"action": "monitored", "monitored": false}}, http.StatusOK)
	if off.Changes != 6 || off.Summary != "Stopped monitoring 6 series" || off.UndoToken == "" {
		t.Fatalf("series off: %+v", off)
	}
	var n int
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM series WHERE monitored = 0`).Scan(&n)
	if n != 6 {
		t.Fatalf("%d series unmonitored", n)
	}
	// An empty filter takes every series (a default's "apply to the library").
	every := w.bulk(t, "/api/v1/series/bulk", map[string]any{"filter": map[string]any{},
		"change": map[string]any{"action": "monitored", "monitored": true}, "dryRun": true}, http.StatusOK)
	if every.Count != 6 || every.Changes != 6 {
		t.Fatalf("every series: %+v", every)
	}
	// Artists: a film profile is refused, a music one taken.
	ids := int64s(t, w.h.app.DB, `SELECT id FROM artists`)
	resp := w.c.do("POST", "/api/v1/music/artists/bulk", map[string]any{"ids": ids, "change": map[string]any{"action": "profile", "profileId": 1}}, nil)
	if b, _ := lastBody.Load().(string); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(b, "Not the same kind") {
		t.Fatalf("artists to a film profile: %d %s", resp.StatusCode, b)
	}
	mv := w.bulk(t, "/api/v1/music/artists/bulk", map[string]any{"ids": ids, "change": map[string]any{"action": "profile", "profileId": musicProfile}}, http.StatusOK)
	if mv.Changes != 4 {
		t.Fatalf("artists: %+v", mv)
	}
	resp = w.c.do("POST", "/api/v1/music/artists/bulk", map[string]any{"ids": ids, "change": map[string]any{"action": "subtitleProfile", "subtitleMode": "none"}}, nil)
	if b, _ := lastBody.Load().(string); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(b, "No subtitles for music") {
		t.Fatalf("subtitles for artists: %d %s", resp.StatusCode, b)
	}
	// Series: no subtitles wanted, then undone.
	none := w.bulk(t, "/api/v1/series/bulk", map[string]any{"filter": map[string]any{"profileId": 1},
		"change": map[string]any{"action": "subtitleProfile", "subtitleMode": "none"}}, http.StatusOK)
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM subtitle_assignments WHERE target_kind = 'series' AND profile_id IS NULL`).Scan(&n)
	if none.Changes != 6 || n != 6 || none.Summary != "6 series now want no subtitles" {
		t.Fatalf("no subtitles: %+v (%d rows)", none, n)
	}
	w.bulk(t, "/api/v1/bulk/undo", map[string]any{"token": none.UndoToken}, http.StatusOK)
	_ = w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT count(*) FROM subtitle_assignments WHERE target_kind = 'series'`).Scan(&n)
	if n != 0 {
		t.Fatalf("after Undo: %d series subtitle rows (want none: back to their quality profile's)", n)
	}
}
