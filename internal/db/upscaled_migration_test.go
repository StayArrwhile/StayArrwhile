package db_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/decision"
)

// TestUpscaledFormatMigration is migration 00041: an upgraded install's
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
		for v, _ := d.SchemaVersion(ctx); v >= 41; v, _ = d.SchemaVersion(ctx) {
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
		film := func(id, profile int) string {
			n := strconv.Itoa(id)
			return `INSERT INTO films (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (` + n + `, ` +
				strconv.Itoa(100+id) + `, 'Film ` + n + `', 'Film ` + n + `', 'film` + n + `', ` + strconv.Itoa(profile) + `, '/films/Film ` + n + `', 1)`
		}
		series := func(id, profile int) string {
			n := strconv.Itoa(id)
			return `INSERT INTO series (id, tmdb_id, title, sort_title, clean_title, profile_id, path, added_at) VALUES (` + n + `, ` +
				strconv.Itoa(200+id) + `, 'Show ` + n + `', 'Show ` + n + `', 'show` + n + `', ` + strconv.Itoa(profile) + `, '/tv/Show ` + n + `', 1)`
		}
		before(t, d,
			profile(1, "Anime Films", "film"), profile(2, "TV Movies", "film"), profile(3, "HD-1080p (Series)", "tv"),
			profile(4, "Shows", "film"), profile(5, "HD-1080p", "film"), profile(6, "Films 4K", "film"),
			profile(7, "Ultra-HD", "tv"), profile(8, "Lossless", "music"), profile(9, "TV HD-1080p", "film"),
			profile(10, "Series 4K", "film"), profile(11, "Kids", "film"), profile(12, "Picky", "film"),
			profile(13, "Sonarr HD", "tv"),
			film(1, 1), film(2, 2), film(5, 5), film(6, 6), film(12, 12), film(13, 13), series(5, 5), series(7, 7), series(10, 10),
			`INSERT INTO settings (key, value_json, updated_at) VALUES ('profiles.defaults', '{"version":1,"filmProfileId":5,"seriesProfileId":11}', 1)`,
			`INSERT INTO custom_formats (id, name, specs_json, created_at, updated_at) VALUES (1, 'HDR', '[]', 1, 1)`,
			`INSERT INTO custom_formats (id, name, specs_json, created_at, updated_at) VALUES (2, 'Bad groups', '[{"name":"groups","implementation":"ReleaseGroupSpecification","value":"^(EVO|FPS|YIFY)$"}]', 1, 1)`,
			`INSERT INTO custom_formats (id, name, specs_json, created_at, updated_at) VALUES (3, 'No AI', '[{"name":"AI","implementation":"ReleaseTitleSpecification","value":"\\bAI.?Upscal"}]', 1, 1)`,
			`INSERT INTO profile_format_scores (profile_id, custom_format_id, score) VALUES (5, 1, 100), (6, 2, -10000), (12, 3, -500)`,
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
		// What a profile is used for decides, not its name or a word in
		// another format's conditions.
		u, i := decision.ScoreUpscaled, decision.ScoreInterpolated
		for p, w := range map[int][2]int{
			1:  {u, i}, // "Anime Films", a film uses it
			2:  {u, i}, // "TV Movies", a film uses it
			3:  {u, 0}, // kind tv, used by nothing yet
			4:  {u, i}, // a film profile used by nothing yet
			5:  {u, i}, // a film and a series use it
			6:  {u, i}, // scores a group list that names a group called FPS
			7:  {u, 0}, // kind tv, a series uses it
			8:  {0, 0}, // music
			9:  {u, 0}, // a default series profile's name, used by nothing
			10: {u, 0}, // only a series uses it
			11: {u, 0}, // the series default, used by nothing yet
			12: {u, i}, // scores its own upscale format (by a pattern of its own)
			13: {u, i}, // kind tv from the *arr import, but a film uses it
		} {
			if gu, gi := score(t, d, p, decision.FormatUpscaled), score(t, d, p, decision.FormatInterpolated); gu != w[0] || gi != w[1] {
				t.Errorf("profile %d scores Upscaled %d and Interpolated %d, want %d and %d", p, gu, gi, w[0], w[1])
			}
		}
		if s := score(t, d, 5, "HDR"); s != 100 {
			t.Errorf("profile 5's own HDR score became %d", s)
		}
		if s := score(t, d, 12, "No AI"); s != -500 {
			t.Errorf("the owner's own upscale score became %d", s)
		}
		var area, detail, next, choices string
		if err := d.SQL.QueryRowContext(ctx, `SELECT area, detail, next_step, choices_json FROM autopilot_cards WHERE card_key = 'notice:upscaled'`).Scan(&area, &detail, &next, &choices); err != nil {
			t.Fatalf("no notice: %v", err)
		}
		for _, want := range []string{
			"StayArrwhile now recognises AI-upscaled and frame-interpolated releases and scores them -10000, so they're never grabbed.",
			"Upscaled went into Anime Films, Films 4K, HD-1080p, HD-1080p (Series), Kids, Picky, Series 4K, Shows, Sonarr HD, TV HD-1080p, TV Movies, Ultra-HD.",
			"Interpolated went into your film profiles, Anime Films, Films 4K, HD-1080p, Picky, Shows, Sonarr HD, TV Movies, not your series ones",
			"Change it in Profiles if you want them.",
			"And a 2160p file whose name gives no source now counts below a named Blu-ray 1080p, so the upgrade search may replace it.",
		} {
			if !strings.Contains(detail, want) {
				t.Errorf("notice %q doesn't say %q", detail, want)
			}
		}
		if area != "notice" || strings.Contains(detail, "kept") || !strings.Contains(next, "Doesn't fit") {
			t.Errorf("notice: area %q, detail %q, next step %q", area, detail, next)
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
		var detail string
		if err := d.SQL.QueryRowContext(ctx, `SELECT detail FROM autopilot_cards WHERE card_key = 'notice:upscaled'`).Scan(&detail); err != nil {
			t.Fatalf("no notice: %v", err)
		}
		if !strings.Contains(detail, "Upscaled went into HD.") || !strings.Contains(detail, "Your own score was kept in UHD.") {
			t.Errorf("notice %q", detail)
		}
	})
}
