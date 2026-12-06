package app_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/importer"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// renumberWorld is Undertow (TMDB 91001) with episode files in Season 01,
// named by renumberPattern, for the tests of the episodes TMDB renumbers
// and of their files' names.
type renumberWorld struct {
	w      *seriesWorld
	sid    int64
	root   string
	season string        // Season 01's folder
	ids    map[int]int64 // media file id by the episode number its file had at the start
}

const renumberPattern = "{Series Title} ({Year})/Season {season:00}/{Series Title} - S{season:00}E{episode:00}"

// newRenumberWorld places a file for each of season 1's episodes in files,
// "episode file <n>", named by its number, with renaming on or off.
func newRenumberWorld(t *testing.T, rename bool, files ...int) *renumberWorld {
	t.Helper()
	return newRenumberWorldWith(t, rename, nil, files...)
}

func newRenumberWorldWith(t *testing.T, rename bool, more func(*app.Options), files ...int) *renumberWorld {
	t.Helper()
	w := newSeriesWorldWith(t, nil, more)
	mediaSettings(t, w.filmWorld, map[string]any{"renameEpisodes": rename, "seriesPattern": renumberPattern})
	sr := w.addSeries(t, map[string]any{"tmdbId": 91001, "monitor": "all"})
	root := filepath.FromSlash(sr["path"].(string))
	r := &renumberWorld{w: w, sid: int64(sr["id"].(float64)), root: root, season: filepath.Join(root, "Season 01"), ids: map[int]int64{}}
	for _, n := range files {
		r.ids[n] = placeHeld(t, w.filmWorld, r.name(n), fmt.Sprintf("episode file %d", n), "episode", r.sid,
			`UPDATE episodes SET file_id = ? WHERE series_id = ? AND season_number = 1 AND episode_number = ?`, r.sid, n)
	}
	return r
}

// name is S01E<n>'s file name by the pattern.
func (r *renumberWorld) name(n int) string {
	return filepath.Join(r.season, fmt.Sprintf("Undertow - S01E%02d.mkv", n))
}

func (r *renumberWorld) srt(n int) string { return strings.TrimSuffix(r.name(n), ".mkv") + ".en.srt" }

// subtitle writes an English subtitle beside S01E<n>'s file, on record as
// that file's, holding body.
func (r *renumberWorld) subtitle(t *testing.T, n int, body string) {
	t.Helper()
	if err := os.WriteFile(r.srt(n), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := r.w.h.app.DB.SQL.Exec(`INSERT INTO subtitle_files (media_file_id, lang, source, path, added_at, updated_at) VALUES (?, 'en', 'sidecar', ?, 1, 1)`,
		r.ids[n], filepath.ToSlash(r.srt(n))); err != nil {
		t.Fatal(err)
	}
}

// tmdbEpisodeID is the fake TMDB's id for Undertow's S01E<n>.
func tmdbEpisodeID(n int) int { return 91001*10000 + 100 + n }

// splitPilot is season 1 with the pilot split in two: every later episode
// up one, each keeping its id.
func splitPilot() []testfakes.Ep {
	eps := testfakes.Shows[0].Seasons[0].Episodes
	out := []testfakes.Ep{
		{Number: 1, Title: "Slipway (Part One)", AirDate: eps[0].AirDate, Type: "standard", ID: tmdbEpisodeID(1)},
		{Number: 2, Title: "Slipway (Part Two)", AirDate: eps[0].AirDate, Type: "standard", ID: 919999002},
	}
	for _, e := range eps[1:] {
		e.ID = tmdbEpisodeID(e.Number)
		e.Number++
		out = append(out, e)
	}
	return out
}

// reordered is season 1 with the episode that was number old at number
// order[old] (ids and titles travel with the episode); reordered(nil) is
// season 1 as it was.
func reordered(order map[int]int) []testfakes.Ep {
	var out []testfakes.Ep
	for _, e := range testfakes.Shows[0].Seasons[0].Episodes {
		e.ID = tmdbEpisodeID(e.Number)
		if to, ok := order[e.Number]; ok {
			e.Number = to
		}
		out = append(out, e)
	}
	return out
}

// refresh gives TMDB season 1 as eps (nil: as it is) and refreshes the
// series, past the metadata cache.
func (r *renumberWorld) refresh(t *testing.T, eps []testfakes.Ep) {
	t.Helper()
	if eps != nil {
		r.w.tmdb.SetSeason(91001, 1, eps)
	}
	r.w.clock.Advance(7 * time.Hour)
	if _, err := r.w.h.app.Series.Refresh(t.Context(), r.sid); err != nil {
		t.Fatal(err)
	}
}

// settle refreshes once the renumbering has held long enough for its
// files to be renamed.
func (r *renumberWorld) settle(t *testing.T) {
	t.Helper()
	r.w.clock.Advance(importer.RenumberSettle)
	r.refresh(t, nil)
}

// holds is the media file id and path on record for S01E<n>.
func (r *renumberWorld) holds(n int) (int64, string) {
	var id int64
	var path string
	_ = r.w.h.app.DB.SQL.QueryRow(`SELECT coalesce(mf.id, 0), coalesce(mf.path, '') FROM episodes e LEFT JOIN media_files mf ON mf.id = e.file_id
		WHERE e.series_id = ? AND e.season_number = 1 AND e.episode_number = ?`, r.sid, n).Scan(&id, &path)
	return id, path
}

func (r *renumberWorld) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := r.w.h.app.DB.SQL.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (r *renumberWorld) marks(t *testing.T) int {
	return r.count(t, `SELECT count(*) FROM renumbered_files`)
}

func (r *renumberWorld) renamedLines(t *testing.T) int {
	return r.count(t, `SELECT count(*) FROM history WHERE series_id = ? AND event = 'renamed'`, r.sid)
}

// contents is a file's text, or "<the error>".
func contents(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(b)
}

// dump logs Season 01 on disk and on record.
func (r *renumberWorld) dump(t *testing.T) {
	t.Helper()
	entries, _ := os.ReadDir(r.season)
	for _, e := range entries {
		t.Logf("  on disk: %-40s %q", e.Name(), contents(filepath.Join(r.season, e.Name())))
	}
	rows, err := r.w.h.app.DB.SQL.Query(`SELECT e.episode_number, e.title, coalesce(mf.id, 0), coalesce(mf.path, '') FROM episodes e
		LEFT JOIN media_files mf ON mf.id = e.file_id WHERE e.series_id = ? AND e.season_number = 1 ORDER BY e.episode_number`, r.sid)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n, id int64
		var title, path string
		_ = rows.Scan(&n, &title, &id, &path)
		t.Logf("  on record: S01E%02d %-22q file %d %s", n, title, id, filepath.Base(path))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("  marks left: %d", r.marks(t))
}

// wantNamed: the episode now numbered n is served by the file that started
// as number was, on record and on disk under S01E<n>'s name.
func (r *renumberWorld) wantNamed(t *testing.T, n, was int) {
	t.Helper()
	id, path := r.holds(n)
	if id != r.ids[was] || filepath.FromSlash(path) != r.name(n) {
		t.Errorf("S01E%02d is served by file %d at %s on record, want file %d (old E%02d) at %s", n, id, filepath.Base(path), r.ids[was], was, filepath.Base(r.name(n)))
	}
	if got, want := contents(r.name(n)), fmt.Sprintf("episode file %d", was); got != want {
		t.Errorf("%s holds %q, want %q: Plex and Jellyfin read the number from the name", filepath.Base(r.name(n)), got, want)
	}
}

// healthCheck is a System screen row.
type healthCheck struct{ ID, Title, Detail, Tone, State, Fix, Href string }

// renumberCheck is the System screen's row about the series' renumbering,
// or nil.
func (r *renumberWorld) renumberCheck(t *testing.T) *healthCheck {
	t.Helper()
	var checks []healthCheck
	expect(t, r.w.c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	for i := range checks {
		if checks[i].ID == fmt.Sprintf("renumbered-%d", r.sid) {
			return &checks[i]
		}
	}
	return nil
}
