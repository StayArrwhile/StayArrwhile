package subtitles

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/db/dbtest"
	"github.com/stayarrwhile/stayarrwhile/internal/settings"
)

func carriedService(t *testing.T) (*Service, *db.DB) {
	t.Helper()
	d := dbtest.Open(t)
	c := clock.NewFake(time.Date(2026, 11, 20, 10, 58, 0, 0, time.UTC))
	s := &Service{DB: d, Settings: settings.New(d, c), Clock: c, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if err := s.EnsureDefaults(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s, d
}

func carry(t *testing.T, d *db.DB, kind, sourceID, app, payload string, target *int64) {
	t.Helper()
	_, err := d.SQL.Exec(`INSERT OR IGNORE INTO migrate_runs (id, started_at, source_json, status) VALUES (1, 0, '{}', 'done')`)
	if err != nil {
		t.Fatal(err)
	}
	outcome := "carried"
	if target != nil {
		outcome = "imported"
	}
	if _, err := d.SQL.Exec(`INSERT INTO migrate_items (source, kind, source_id, run_id, app, title, outcome, target_id, payload_json, at)
VALUES (?, ?, ?, 1, ?, ?, ?, ?, ?, 0)`, "http://"+app, kind, sourceID, app, kind+" "+sourceID, outcome, target, payload); err != nil {
		t.Fatal(err)
	}
}

// TestCarriedEnglishOnly: the D2Import choice "English only" narrows
// Bazarr's "English + Welsh" to the existing "English" profile.
func TestCarriedEnglishOnly(t *testing.T) {
	s, d := carriedService(t)
	ctx := context.Background()
	carry(t, d, "subtitle_profile", "1", "bazarr", `{"choice":"first","profile":{"profileId":1,"name":"English + Welsh",
		"items":[{"language":"en","forced":"False","hi":"False"},{"language":"cy","forced":"False","hi":"False"}]}}`, nil)
	notes, err := s.ConsumeCarried(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	ps, _ := s.ListProfiles(ctx)
	if len(ps) != 1 || ps[0].Name != "English" || len(notes) != 0 {
		t.Fatalf("profiles = %+v, notes %v", ps, notes)
	}
	var reason string
	_ = d.SQL.QueryRow(`SELECT reason FROM migrate_items WHERE kind = 'subtitle_profile'`).Scan(&reason)
	if reason != "matched the existing subtitle profile “English”" {
		t.Fatalf("reason = %q", reason)
	}
}

// TestCarriedPerItem: two Bazarr profiles, used by different films and
// series, are set on each title; a forced-only, HI-only profile keeps its flags.
func TestCarriedPerItem(t *testing.T) {
	s, d := carriedService(t)
	ctx := context.Background()
	carry(t, d, "subtitle_profile", "1", "bazarr", `{"choice":"map","profile":{"profileId":1,"name":"English + Welsh",
		"items":[{"language":"en","forced":"Both","hi":"False"},{"language":"cy","forced":"False","hi":"False"}]}}`, nil)
	carry(t, d, "subtitle_profile", "2", "bazarr", `{"choice":"map","profile":{"profileId":2,"name":"French forced",
		"items":[{"language":"fr","forced":"True","hi":"True"}]}}`, nil)
	film7, film8, series3 := int64(70), int64(80), int64(30)
	carry(t, d, "film", "7", "radarr", "", &film7)
	carry(t, d, "film", "8", "radarr", "", &film8)
	carry(t, d, "series", "3", "sonarr", "", &series3)
	carry(t, d, "subtitle_assignments", "movies", "bazarr", `{"data":[{"profileId":1,"radarrId":7},{"profileId":2,"radarrId":8}]}`, nil)
	carry(t, d, "subtitle_assignments", "series", "bazarr", `{"data":[{"profileId":2,"sonarrSeriesId":3}]}`, nil)

	// While Sonarr series are still coming in, assignments wait.
	if _, err := s.ConsumeCarried(ctx, true); err != nil {
		t.Fatal(err)
	}
	var waiting int
	_ = d.SQL.QueryRow(`SELECT count(*) FROM migrate_items WHERE kind = 'subtitle_assignments' AND consumed_at = 0`).Scan(&waiting)
	if waiting != 2 {
		t.Fatalf("assignments consumed early: %d waiting", waiting)
	}
	if _, err := s.ConsumeCarried(ctx, false); err != nil {
		t.Fatal(err)
	}
	ew, _ := s.DB.Q.GetSubtitleProfileByName(ctx, "English + Welsh")
	ff, _ := s.DB.Q.GetSubtitleProfileByName(ctx, "French forced")
	// A forced-only Bazarr profile becomes "Only what I can't understand"
	// (item 115): forced 'only' with by_audio.
	if ew.Forced != "also" || ff.Forced != "only" || ff.ByAudio != 1 || ew.ByAudio != 0 || ff.HearingImpaired != "only" || ew.HearingImpaired != "avoid" {
		t.Fatalf("profiles = %+v / %+v", ew, ff)
	}
	for _, c := range []struct {
		kind string
		id   int64
		want int64
	}{{"film", 70, ew.ID}, {"film", 80, ff.ID}, {"series", 30, ff.ID}} {
		if mode, pid := s.assignment(ctx, c.kind, c.id); mode != ModeProfile || pid != c.want {
			t.Errorf("%s %d = %s %d, want %d", c.kind, c.id, mode, pid, c.want)
		}
	}
	// The default stays "English": not every title used one profile.
	st, _ := s.LoadSettings(ctx)
	if p, _ := s.GetProfile(ctx, st.DefaultProfileID); p.Name != "English" {
		t.Fatalf("default = %+v", p)
	}
	// Idempotent.
	before, _ := s.ListProfiles(ctx)
	if _, err := s.ConsumeCarried(ctx, false); err != nil {
		t.Fatal(err)
	}
	if after, _ := s.ListProfiles(ctx); len(after) != len(before) {
		t.Fatalf("profiles %d → %d", len(before), len(after))
	}
}
