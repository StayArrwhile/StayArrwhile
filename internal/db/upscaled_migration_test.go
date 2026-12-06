package db_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// TestUpscaledFormatMigration is migration 00040: an upgraded install's
// film and series profiles score the Upscaled format -10000, and its film
// profiles the Interpolated one, as a new install's do, except a profile
// that already scores a format about either; a one-time notice says so,
// and the files are scored again. A new install is left to the app's
// seeding.
func TestUpscaledFormatMigration(t *testing.T) {
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	open := func(t *testing.T) *db.DB {
		t.Helper()
		d, err := db.Open(ctx, filepath.Join(t.TempDir(), "stayarrwhile.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = d.Close() })
		if err := d.Migrate(ctx, log); err != nil {
			t.Fatal(err)
		}
		return d
	}
	before := func(t *testing.T, d *db.DB, setup ...string) {
		t.Helper()
		for v, _ := d.SchemaVersion(ctx); v >= 40; v, _ = d.SchemaVersion(ctx) {
			if err := d.RollbackLast(ctx); err != nil {
				t.Fatal(err)
			}
		}
		for _, q := range setup {
			if _, err := d.SQL.ExecContext(ctx, q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
		if err := d.Migrate(ctx, log); err != nil {
			t.Fatal(err)
		}
	}
	count := func(t *testing.T, d *db.DB, q string, args ...any) int {
		t.Helper()
		var n int
		if err := d.SQL.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	score := func(t *testing.T, d *db.DB, profile int, format string) int {
		t.Helper()
		var n int
		_ = d.SQL.QueryRowContext(ctx, `SELECT s.score FROM profile_format_scores s JOIN custom_formats f ON f.id = s.custom_format_id
			WHERE s.profile_id = ? AND f.name = ?`, profile, format).Scan(&n)
		return n
	}
	profile := func(id int, name, kind string) string {
		return `INSERT INTO quality_profiles (id, name, kind, cutoff, items_json, created_at, updated_at) VALUES (` +
			strconv.Itoa(id) + `, '` + name + `', '` + kind + `', 1, '[]', 1, 1)`
	}

	t.Run("a new install", func(t *testing.T) {
		d := open(t)
		if n := count(t, d, `SELECT count(*) FROM custom_formats WHERE name IN ('Upscaled', 'Interpolated')`); n != 0 {
			t.Error("a new install got the formats from the migration; the app seeds them with the profiles")
		}
		if n := count(t, d, `SELECT count(*) FROM autopilot_cards`); n != 0 {
			t.Error("a new install got the notice")
		}
	})

	t.Run("an upgraded install", func(t *testing.T) {
		d := open(t)
		before(t, d,
			profile(1, "HD-1080p", "film"),
			profile(2, "My 4K", "film"),
			profile(3, "Picky", "film"),
			profile(4, "Lossless", "music"),
			profile(5, "TV HD-1080p", "film"),
			profile(6, "Shows", "film"),
			profile(7, "Smooth", "film"),
			`INSERT INTO series (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 200, 'Undertow', 'Undertow', 'undertow', 6, '/tv/Undertow', 1)`,
			`INSERT INTO series (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (2, 201, 'Driftline', 'Driftline', 'driftline', 1, '/tv/Driftline', 1)`,
			`INSERT INTO films (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (1, 100, 'Northlight', 'Northlight', 'northlight', 1, '/films/Northlight', 1)`,
			`INSERT INTO custom_formats (id, name, specs_json, created_at, updated_at) VALUES (1, 'HDR', '[]', 1, 1)`,
			`INSERT INTO custom_formats (id, name, specs_json, created_at, updated_at) VALUES (2, 'No AI', '[{"name":"AI","implementation":"ReleaseTitleSpecification","value":"\\bAI.?Upscal"}]', 1, 1)`,
			`INSERT INTO custom_formats (id, name, specs_json, created_at, updated_at) VALUES (3, 'Smooth motion', '[{"name":"60","implementation":"ReleaseTitleSpecification","value":"\\b60fps\\b"}]', 1, 1)`,
			`INSERT INTO profile_format_scores (profile_id, custom_format_id, score) VALUES (2, 1, 100), (3, 2, -500), (7, 3, 50)`,
			`INSERT INTO settings (key, value_json, updated_at) VALUES ('files.rescored_v043', 'true', 1)`,
		)
		for _, name := range []string{decision.FormatUpscaled, decision.FormatInterpolated} {
			var specs string
			if err := d.SQL.QueryRowContext(ctx, `SELECT specs_json FROM custom_formats WHERE name = ?`, name).Scan(&specs); err != nil {
				t.Fatalf("no %s format: %v", name, err)
			}
			var got []decision.FormatSpec
			if err := json.Unmarshal([]byte(specs), &got); err != nil {
				t.Fatal(err)
			}
			var want []decision.FormatSpec
			for _, f := range decision.DefaultVideoFormats() {
				if f.Name == name {
					want = f.Specs
				}
			}
			if len(got) != 1 || len(want) != 1 || got[0].Name != want[0].Name || got[0].Implementation != want[0].Implementation ||
				got[0].Value != want[0].Value || got[0].Negate || got[0].Required {
				t.Fatalf("the migration's %s condition isn't the default format's:\n got %+v\nwant %+v", name, got, want)
			}
		}
		// Profile id → the Upscaled and Interpolated scores it should have.
		for p, w := range map[int][2]int{
			1: {decision.ScoreUpscaled, decision.ScoreInterpolated}, // films and a series use it
			2: {decision.ScoreUpscaled, decision.ScoreInterpolated}, // used by nothing
			3: {0, decision.ScoreInterpolated},                      // scores its own upscale format
			4: {0, 0},                                               // music
			5: {decision.ScoreUpscaled, 0},                          // named like a series default
			6: {decision.ScoreUpscaled, 0},                          // only a series uses it
			7: {decision.ScoreUpscaled, 0},                          // scores its own frame-rate format
		} {
			if u, i := score(t, d, p, decision.FormatUpscaled), score(t, d, p, decision.FormatInterpolated); u != w[0] || i != w[1] {
				t.Errorf("profile %d scores Upscaled %d and Interpolated %d, want %d and %d", p, u, i, w[0], w[1])
			}
		}
		if s := score(t, d, 2, "HDR"); s != 100 {
			t.Errorf("profile 2's own HDR score became %d", s)
		}
		if s := score(t, d, 3, "No AI"); s != -500 {
			t.Errorf("the owner's own upscale score became %d", s)
		}
		if s := score(t, d, 7, "Smooth motion"); s != 50 {
			t.Errorf("the owner's own frame-rate score became %d", s)
		}
		var area, detail, choices string
		if err := d.SQL.QueryRowContext(ctx, `SELECT area, detail, choices_json FROM autopilot_cards WHERE card_key = 'notice:upscaled'`).Scan(&area, &detail, &choices); err != nil {
			t.Fatalf("no notice: %v", err)
		}
		if area != "notice" || detail != "StayArrwhile now recognises AI-upscaled and frame-interpolated releases and scores them -10000 in your profiles, so they're never grabbed. Change it in Profiles if you want them." {
			t.Errorf("notice: area %q, detail %q", area, detail)
		}
		var cs []struct{ Action, Label string }
		if err := json.Unmarshal([]byte(choices), &cs); err != nil || len(cs) != 2 {
			t.Errorf("notice choices %s: %v", choices, err)
		}
		if n := count(t, d, `SELECT count(*) FROM settings WHERE key = 'files.rescored_v043'`); n != 0 {
			t.Error("the files aren't marked to be scored again")
		}
	})

	t.Run("an install with its own Upscaled format", func(t *testing.T) {
		d := open(t)
		own := `[{"name":"Upscaled","implementation":"ReleaseTitleSpecification","value":"\\b(Upscaled|AI4K)\\b"}]`
		before(t, d,
			profile(1, "UHD", "film"),
			profile(2, "HD", "film"),
			`INSERT INTO custom_formats (id, name, specs_json, created_at, updated_at) VALUES (7, 'upscaled', '`+own+`', 1, 1)`,
			`INSERT INTO profile_format_scores (profile_id, custom_format_id, score) VALUES (1, 7, -2000)`,
		)
		if n := count(t, d, `SELECT count(*) FROM custom_formats WHERE specs_json = ?`, own); n != 1 {
			t.Error("the owner's Upscaled format was replaced")
		}
		if s := score(t, d, 1, "Upscaled"); s != -2000 {
			t.Errorf("the owner's score became %d", s)
		}
		if s := score(t, d, 2, "Upscaled"); s != decision.ScoreUpscaled {
			t.Errorf("the profile that didn't score it got %d, want %d on the owner's format", s, decision.ScoreUpscaled)
		}
	})
}
