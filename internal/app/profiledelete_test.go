package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// TestDeleteProfileChecks is field notes item 95: quality profiles couldn't
// be deleted from the page, and the server's checks had gaps. It refused
// one films or artists use, but not series (a raw database error, since
// series.profile_id has no ON DELETE), nor the films and series defaults,
// and a person allowed only that profile silently lost it. Now an in-use
// profile is refused with what holds it, in words; "Move them to…" moves
// everything on it in one go, and then it deletes.
func TestDeleteProfileChecks(t *testing.T) {
	w := newSeriesWorld(t, nil)
	ctx := context.Background()
	newProfile := func(name string) float64 {
		t.Helper()
		var p map[string]any
		expect(t, w.c.do("GET", "/api/v1/profiles/"+jsonNum(float64(w.profiles["HD-1080p"])), nil, &p), http.StatusOK)
		delete(p, "id")
		p["name"] = name
		var out map[string]any
		expect(t, w.c.do("POST", "/api/v1/profiles", p, &out), http.StatusCreated)
		return out["id"].(float64)
	}
	del := func(id float64) (int, string) {
		t.Helper()
		resp := w.c.do("DELETE", "/api/v1/profiles/"+jsonNum(id), nil, nil)
		body, _ := lastBody.Load().(string)
		return resp.StatusCode, body
	}

	// Unused: deleted.
	if st, body := del(newProfile("Best Quality (Series)")); st != http.StatusNoContent {
		t.Fatalf("unused profile: %d %s", st, body)
	}

	// A series uses it: refused in words, not a database error.
	tv := newProfile("Old Anime (Series)")
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "none", "profileId": tv})
	if st, body := del(tv); st != http.StatusConflict || !strings.Contains(body, "1 series uses this profile.") || !strings.Contains(body, "Move them to another profile first") {
		t.Fatalf("profile a series uses: %d %s", st, body)
	}
	// A person allowed it as well.
	res, err := w.h.app.DB.SQL.ExecContext(ctx, `INSERT INTO users (username, display_name, role, auth_source, created_at, updated_at)
		VALUES ('sam', 'Sam', 'member', 'local', 1, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	sam, _ := res.LastInsertId()
	if _, err := w.h.app.DB.SQL.ExecContext(ctx, `INSERT INTO user_profiles (user_id, profile_id, position) VALUES (?, ?, 0)`, sam, int64(tv)); err != nil {
		t.Fatal(err)
	}
	var use map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles/"+jsonNum(tv)+"/usage", nil, &use), http.StatusOK)
	if use["words"] != "1 series uses this profile, and Sam may request with it" || use["inUse"] != true || use["series"] != float64(1) {
		t.Fatalf("usage: %v", use)
	}

	// The films default: refused.
	hd := float64(w.profiles["HD-1080p"])
	var defs map[string]any
	expect(t, w.c.do("GET", "/api/v1/profiles/defaults", nil, &defs), http.StatusOK)
	filmDefault := defs["filmProfileId"].(float64)
	if st, body := del(filmDefault); st != http.StatusConflict || !strings.Contains(body, "the films default") {
		t.Fatalf("the films default: %d %s", st, body)
	}

	// Move them to HD-1080p: the series, Sam's allowance, and then it deletes.
	var mv map[string]any
	expect(t, w.c.do("POST", "/api/v1/profiles/"+jsonNum(tv)+"/move", map[string]any{"toId": hd}, &mv), http.StatusOK)
	if mv["series"] != float64(1) || mv["people"] != float64(1) || mv["toName"] != "HD-1080p" {
		t.Fatalf("move: %v", mv)
	}
	var got map[string]any
	expect(t, w.c.do("GET", "/api/v1/series/"+jsonNum(sr["id"].(float64)), nil, &got), http.StatusOK)
	if got["profileId"] != hd {
		t.Errorf("series profile after the move: %v", got["profileId"])
	}
	allowed := int64s(t, w.h.app.DB, `SELECT profile_id FROM user_profiles WHERE user_id = ?`, sam)
	if len(allowed) != 1 || allowed[0] != int64(hd) {
		t.Errorf("Sam's profiles after the move: %v (want HD-1080p only)", allowed)
	}
	if st, body := del(tv); st != http.StatusNoContent {
		t.Fatalf("after the move: %d %s", st, body)
	}

	// A move to a music profile is refused.
	var music int64
	if err := w.h.app.DB.SQL.QueryRowContext(ctx, `SELECT id FROM quality_profiles WHERE kind = 'music' LIMIT 1`).Scan(&music); err != nil {
		t.Fatal(err)
	}
	resp := w.c.do("POST", "/api/v1/profiles/"+jsonNum(hd)+"/move", map[string]any{"toId": music}, nil)
	if body, _ := lastBody.Load().(string); resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(body, "Not the same kind") {
		t.Errorf("move to a music profile: %d %s", resp.StatusCode, body)
	}
}
