package db_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stayarrwhile/stayarrwhile/internal/db"
)

// bigTables grow with the library or with time. A full scan of one of
// them on a hot path is what makes a 10k library slow.
var bigTables = map[string]bool{
	"films": true, "series": true, "episodes": true, "seasons": true, "media_files": true, "history": true,
	"downloads": true, "artists": true, "albums": true, "album_releases": true, "tracks": true, "jobs": true,
	"indexer_calls": true, "indexer_stats": true, "requests": true, "request_votes": true, "subtitle_files": true,
	"subtitle_searches": true, "notify_outbox": true, "migrate_items": true, "media_server_items": true,
	"watchlist_items": true, "storm_warnings": true, "blocklist": true, "metadata_cache": true, "sessions": true,
}

// fullScans are the queries allowed to read a whole big table, and why.
// Every other query must use an index (EXPLAIN QUERY PLAN says SEARCH, or
// SCAN … USING [COVERING] INDEX).
var fullScans = map[string]string{
	// Whole-library reads: the grid, exports and once-a-day jobs read every row by design.
	"ListAllSeries": "the Series grid lists every series", "ListArtists": "the Music grid lists every artist",
	"ListAllEpisodes": "disk scan and exports", "ListAllAlbums": "refresh and exports", "ListFilmsWithFiles": "Overview cutoff count reads every film with a file",
	"ListAllMediaFiles": "disk scan", "ListAllFilms": "disk scan, exports and the Radarr compat list", "SeriesStats": "the Series grid's counts",
	"SeriesFileSizes": "the Series grid's sizes", "ArtistStats": "the Music grid's counts", "FilmStateCounts": "the Films filter counts",
	"FilmStateCountsCerts": "the Films filter counts (kids)", "CountFilms": "sidebar count (one integer)", "CountSeries": "sidebar count",
	"CountArtists": "sidebar count", "EpisodePressure": "the barometer counts every aired episode once",
	"ListCachedCoverAlbums": "the Music grid's covers", "AverageMediaFileSize": "storm disk forecast, hourly",
	"ListAllStormWarnings": "hourly evaluation over a small table", "DeleteOldStormWarnings": "hourly clean-up",
	"PruneFinishedJobs": "hourly housekeeping", "PruneCache": "hourly housekeeping", "PruneSessions": "hourly housekeeping",
	"ListAllTracks": "refresh", "ListMigrateItems": "the import report", "ListCarriedItems": "start-up carry-over",
	"ListWantedFilms": "missing search; ordered by a computed availability",
	// Small or newest-first-with-a-limit reads, and rare owner actions.
	"ListJobs": "newest first with a limit (a status uses ListJobsByStatus)", "ListNotifications": "newest first with a limit",
	"CountHistory": "the History page's total (about 1 ms per 10,000 rows)", "CountFilmFiles": "one count",
	"SumMediaFileSizes": "one sum for the disk readout", "ListAllVotes": "every \"Me too\" for the Requests list",
	"ListStormWarnings": "status != 'cleared' over a small, pruned table", "PruneIndexerCalls": "hourly housekeeping",
	"ListMonitoredFilmsAll": "RSS matching reads every monitored film", "ListFilmsAwaitingHomeRelease": "hourly storm rule",
	"ListUpgradableSubtitles": "every 6 hours, at most 100", "ListMigrateItemKeys": "the one-off *arr import",
	"GetRequestBySeerr": "the one-off Seerr import", "SearchFilmsByTitle": "⌘K substring search (no index serves LIKE '%…%')",
	"SearchSeriesByTitle": "⌘K substring search (no index serves LIKE '%…%')",
	"DeleteUser":          "a rare owner action (requests.decided_by isn't indexed)",
	// v0.4.0: the autopilot.
	"ResumeStoppedSubtitleSearches": "a rare owner action (Try again on the autopilot's card)",
	// v0.4.3.
	"ArtistsBehind": "System health's music line: one count over the artists, beside CountArtists (item 114)",
}

var queryRE = regexp.MustCompile("(?s)const \\w+ = `-- name: (\\w+) :\\w+\\n(.*?)`")

// TestHotQueryPlans runs EXPLAIN QUERY PLAN on every query sqlc generated
// (phase 9 performance review) and fails on a full scan of a big table
// that isn't listed in fullScans with a reason.
func TestHotQueryPlans(t *testing.T) {
	ctx := context.Background()
	d, err := db.Open(ctx, filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if err := d.Migrate(ctx, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join("gen", "*.sql.go"))
	checked, scans := 0, 0
	var problems []string
	for _, f := range files {
		b, err := os.ReadFile(f) //nolint:gosec // generated files in this package
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range queryRE.FindAllStringSubmatch(string(b), -1) {
			name, sql := m[1], strings.TrimSpace(m[2])
			upper := strings.ToUpper(strings.TrimSpace(stripComments(sql)))
			if !strings.HasPrefix(upper, "SELECT") && !strings.HasPrefix(upper, "UPDATE") && !strings.HasPrefix(upper, "DELETE") && !strings.HasPrefix(upper, "WITH") {
				continue
			}
			// sqlc's slice placeholders aren't SQL until expanded.
			sql = slice.ReplaceAllString(sql, "?")
			rows, err := d.SQL.QueryContext(ctx, "EXPLAIN QUERY PLAN "+sql, placeholders(sql)...)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			checked++
			var bad []string
			func() {
				defer func() { _ = rows.Close() }()
				for rows.Next() {
					var id, parent, notused int
					var detail string
					if err := rows.Scan(&id, &parent, &notused, &detail); err != nil {
						t.Fatal(err)
					}
					f := strings.Fields(detail)
					if len(f) >= 2 && f[0] == "SCAN" && bigTables[f[1]] && !strings.Contains(detail, "USING") {
						bad = append(bad, detail)
					}
				}
				if err := rows.Err(); err != nil {
					t.Fatal(err)
				}
			}()
			if len(bad) == 0 {
				continue
			}
			scans++
			if _, ok := fullScans[name]; !ok {
				problems = append(problems, name+": "+strings.Join(bad, "; "))
			}
		}
	}
	sort.Strings(problems)
	t.Logf("%d queries planned; %d read a big table whole by design (listed with a reason)", checked, scans-len(problems))
	if checked < 300 {
		t.Fatalf("only %d queries found; is the generated code where this test looks?", checked)
	}
	for _, p := range problems {
		t.Errorf("full scan: %s", p)
	}
}

var slice = regexp.MustCompile(`/\*SLICE:\w+\*/\?`)

var numbered = regexp.MustCompile(`\?(\d+)`)

// placeholders binds every parameter to 0 (the plan doesn't depend on it).
func placeholders(sql string) []any {
	n := 0
	for _, m := range numbered.FindAllStringSubmatch(sql, -1) {
		var v int
		for _, c := range m[1] {
			v = v*10 + int(c-'0')
		}
		n = max(n, v)
	}
	// A bare ? takes the next number after the highest ?N.
	n += strings.Count(sql, "?") - len(numbered.FindAllString(sql, -1))
	args := make([]any, n)
	for i := range args {
		args[i] = 0
	}
	return args
}

func stripComments(sql string) string {
	var out []string
	for _, line := range strings.Split(sql, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}
