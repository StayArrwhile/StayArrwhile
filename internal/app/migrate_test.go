package app_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
	"github.com/stayarrwhile/stayarrwhile/internal/db"
	"github.com/stayarrwhile/stayarrwhile/internal/itemlock"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate"
	"github.com/stayarrwhile/stayarrwhile/internal/migrate/migratetest"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// TestMain doubles as the child StayArrwhile process for the kill test.
func TestMain(m *testing.M) {
	if dir := os.Getenv("STAYARR_TEST_CHILD_DIR"); dir != "" {
		runChild(dir)
		return
	}
	// F35 stage 2: every test here also checks that nothing waits for a
	// title's turn while holding another out of order (by kind, then id),
	// which could leave two paths waiting on each other for good
	// (internal/itemlock/order.go).
	found := itemlock.CheckOrder()
	code := m.Run()
	if bad := found(); len(bad) > 0 {
		fmt.Fprintf(os.Stderr, "\n%d waits for a title's turn out of order:\n%s\n", len(bad), strings.Join(bad, "\n"))
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

// runChild serves StayArrwhile on dir until killed, writing its address to
// dir/addr.
func runChild(dir string) {
	cfg := config.Defaults()
	cfg.ConfigDir = dir
	cfg.MediaDir = filepath.Join(dir, "media")
	a, err := app.Build(context.Background(), cfg, app.Options{
		Version: "test", Web: webFS, Stdout: io.Discard, Argon: &auth.Argon2Params{Memory: 1024, Time: 1, Threads: 1}, IndexerDefinitions: shippedDefinitions(),
		UnguardedHTTP: true, MigrateRate: 1e6, MigrateItemDelay: 15 * time.Millisecond,
		MusicBrainzURL: "http://127.0.0.1:9", CoverArtURL: "http://127.0.0.1:9", // never the real ones
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := a.StartWork(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	_ = os.WriteFile(filepath.Join(dir, "addr.tmp"), []byte(ln.Addr().String()), 0o600)
	_ = os.Rename(filepath.Join(dir, "addr.tmp"), filepath.Join(dir, "addr"))
	_ = http.Serve(ln, a.API.Handler()) //nolint:gosec // test child
}

// --- a small client for any base URL ---

type rc struct {
	t    *testing.T
	base string
	http *http.Client
}

func newRC(t *testing.T, base string) *rc {
	jar, _ := cookiejar.New(nil)
	return &rc{t: t, base: base, http: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
}

func (c *rc) do(method, path string, body, out any) int {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", c.base)
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if out != nil && len(b) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			c.t.Fatalf("%s %s: %v (%.300s)", method, path, err, b)
		}
	}
	if resp.StatusCode >= 400 {
		c.t.Logf("%s %s = %d: %.500s", method, path, resp.StatusCode, b)
	}
	return resp.StatusCode
}

func (c *rc) must(method, path string, body, out any, want int) {
	c.t.Helper()
	if got := c.do(method, path, body, out); got != want {
		c.t.Fatalf("%s %s = %d, want %d", method, path, got, want)
	}
}

// fakeArr serves a fixture stack; apps outside it each have a refused
// address of their own, held for the test.
func fakeArr(t *testing.T, stack map[string]string) (map[string]string, *migratetest.Recorder) {
	t.Helper()
	rec := migratetest.NewRecorder()
	urls := map[string]string{}
	for _, k := range migrate.Kinds {
		dir, ok := stack[string(k)]
		if !ok {
			urls[string(k)] = testfakes.RefusedURL(t)
			continue
		}
		srv := httptest.NewServer(migratetest.Handler(string(k), filepath.Join(migratetest.Dir(), dir), migratetest.Key(string(k)), rec))
		t.Cleanup(srv.Close)
		urls[string(k)] = srv.URL
	}
	oneAddressEach(t, urls)
	return urls, rec
}

// oneAddressEach: no two apps share an address (kind to URL). One app's
// probe would reach another's fake (v0.4.4 step 4: Lidarr's snapshot
// showed Sonarr's address).
func oneAddressEach(t *testing.T, urls map[string]string) {
	t.Helper()
	seen := map[string]string{}
	for _, k := range migrate.Kinds {
		u, ok := urls[string(k)]
		if !ok {
			continue
		}
		if other, dup := seen[u]; dup {
			t.Fatalf("%s and %s share the address %s", other, k, u)
		}
		seen[u] = string(k)
	}
}

func sourcesBody(urls map[string]string) map[string]any {
	var apps []map[string]any
	for _, k := range migrate.Kinds {
		key := migratetest.Key(string(k))
		apps = append(apps, map[string]any{"kind": k, "url": urls[string(k)], "enabled": true, "apiKey": key})
	}
	return map[string]any{"host": "127.0.0.1", "apps": apps}
}

type runView struct {
	ID       int64  `json:"id"`
	Status   string `json:"status"`
	Error    string `json:"error"`
	Progress struct {
		Done, Total int
		Step        string
	} `json:"progress"`
	Plan *struct {
		Counts    map[string]int `json:"counts"`
		Conflicts []struct {
			ID, Chosen string
		} `json:"conflicts"`
		Blockers []struct{ Title string } `json:"blockers"`
		Roots    []struct {
			Source, Local, Status string
		} `json:"roots"`
	} `json:"plan"`
	Report *struct {
		Totals []struct {
			Kind                                       string
			Imported, Merged, Carried, Skipped, Failed int
		} `json:"totals"`
		Safety struct {
			RequestsToOldApps, WritesToOldApps int64
		} `json:"safety"`
		Notes []string `json:"notes"`
	} `json:"report"`
}

// waitJobDone waits for the newest job of a kind to finish, however long it
// takes up to limit: a job that is running or waiting to retry is given its
// time, and one that failed or was cancelled fails the test at once, with
// its message.
func waitJobDone(t *testing.T, c *rc, kind string, limit time.Duration) {
	t.Helper()
	var last map[string]any
	for end := time.Now().Add(limit); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		var list []map[string]any
		if c.do("GET", "/api/v1/system/jobs?limit=200", nil, &list) != http.StatusOK {
			continue
		}
		for _, j := range list { // newest first
			if j["kind"] != kind {
				continue
			}
			last = j
			switch j["status"] {
			case "done":
				return
			case "failed", "cancelled":
				t.Fatalf("the %s job ended %v: %v\n%s", kind, j["status"], j["message"], filterLogs(logsOf(t)))
			}
			break
		}
	}
	t.Fatalf("the %s job didn't finish in %s; last seen: %v\n%s", kind, limit, last, filterLogs(logsOf(t)))
}

func waitRun(t *testing.T, c *rc, path string, until func(runView) bool, d time.Duration) runView {
	t.Helper()
	if raceEnabled {
		d *= 10 // the race detector slows the pure-Go SQLite many times over
	}
	deadline := time.Now().Add(d)
	var v runView
	for time.Now().Before(deadline) {
		v = runView{}
		if c.do("GET", path, nil, &v) == http.StatusOK && until(v) {
			return v
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting on %s: %+v", path, v)
	return v
}

// rootsFor maps the fixtures' /media folders to the temp disk.
func rootsFor(media string) map[string]any {
	m := filepath.ToSlash(media)
	return map[string]any{"/media/films": m + "/films", "/media/tv": m + "/tv", "/media/music": m + "/music"}
}

type fileState struct {
	sum   string
	size  int64
	mtime time.Time
}

// diskState records every file under dir: checksum, size and mtime.
func diskState(t *testing.T, dir string) map[string]fileState {
	t.Helper()
	out := map[string]fileState{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p) //nolint:gosec // test temp dir
		if err != nil {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		h := sha256.Sum256(b)
		out[p] = fileState{hex.EncodeToString(h[:]), st.Size(), st.ModTime()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func countRows(t *testing.T, d *db.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := d.SQL.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return n
}

// TestImportLinksFilesInPlace runs the whole import against the design
// fixture: the counts land in the library, files are linked where they
// sit (checksums, sizes, mtimes and the listing are unchanged), data with
// no home yet is carried, and the old apps only ever see GETs.
func TestImportLinksFilesInPlace(t *testing.T) {
	dir := t.TempDir()
	media := filepath.Join(dir, "media")
	n, err := migratetest.MakeDisk(media, migratetest.Primary)
	if err != nil || n < 1000 {
		t.Fatalf("disk: %d files, %v", n, err)
	}
	before := diskState(t, media)
	urls, rec := fakeArr(t, migratetest.Primary)
	h := bootWith(t, dir, func(o *app.Options) { o.UnguardedHTTP, o.MigrateRate = true, 1e6 })
	createOwner(t, h.client())
	c := newRC(t, h.srv.URL)
	c.must("POST", "/api/v1/auth/login", map[string]any{"username": "owner", "password": ownerPassword}, nil, http.StatusOK)

	c.must("PUT", "/api/v1/migrate/sources", sourcesBody(urls), nil, http.StatusOK)
	var run runView
	c.must("POST", "/api/v1/migrate/scan", nil, &run, http.StatusAccepted)
	v := waitRun(t, c, "/api/v1/migrate/latest", func(v runView) bool { return v.Status == "planned" || v.Status == "failed" }, 30*time.Second)
	if v.Status != "planned" {
		t.Fatalf("scan: %+v", v)
	}
	// Mapped to the temp disk, the three films without files show up.
	var plan struct {
		Counts    map[string]int `json:"counts"`
		Conflicts []struct{ ID string }
		Blockers  []struct{ Title string }
	}
	c.must("PUT", fmt.Sprintf("/api/v1/migrate/runs/%d/decisions", v.ID), map[string]any{"conflicts": map[string]string{}, "roots": rootsFor(media)}, &plan, http.StatusOK)
	if plan.Counts["films"] != 412 || plan.Counts["filmsOnDisk"] != 409 || plan.Counts["filmsMissing"] != 3 || len(plan.Blockers) != 0 || len(plan.Conflicts) != 4 {
		t.Fatalf("plan counts %v, %d conflicts, blockers %v", plan.Counts, len(plan.Conflicts), plan.Blockers)
	}
	c.must("POST", fmt.Sprintf("/api/v1/migrate/runs/%d/start", v.ID), map[string]any{"conflicts": map[string]string{"missing-files": "wanted"}, "roots": rootsFor(media)}, nil, http.StatusAccepted)
	done := waitRun(t, c, fmt.Sprintf("/api/v1/migrate/runs/%d", v.ID), func(v runView) bool { return v.Status == "done" || v.Status == "failed" }, 60*time.Second)
	if done.Status != "done" || done.Report == nil {
		t.Fatalf("run: %+v", done)
	}

	d := h.app.DB
	if n := countRows(t, d, "SELECT COUNT(*) FROM films"); n != 412 {
		t.Errorf("films = %d", n)
	}
	if n := countRows(t, d, "SELECT COUNT(*) FROM media_files WHERE kind = 'film'"); n != 409 {
		t.Errorf("film files = %d", n)
	}
	if n := countRows(t, d, "SELECT COUNT(*) FROM films WHERE file_id IS NULL AND title IN ('Marrowfield','Tidewrack','Ninth Lantern') AND monitored = 1"); n != 3 {
		t.Errorf("wanted films without files = %d", n)
	}
	// Every linked file is the file on disk, at its own path.
	rows, err := d.SQL.Query("SELECT path FROM media_files")
	if err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				t.Fatal(err)
			}
			if _, ok := before[filepath.FromSlash(p)]; !ok {
				t.Errorf("linked %s, which isn't one of the files on disk", p)
			}
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}()
	for q, want := range map[string]int{
		// HD-1080p, UHD-2160p, Kids + StayArrwhile's Any (music profiles are counted below).
		"SELECT COUNT(*) FROM quality_profiles WHERE kind != 'music'":                                             10, // the nine v0.2.1 defaults and the one imported
		"SELECT COUNT(*) FROM custom_formats WHERE name NOT IN ('24-bit', '96 kHz and up', 'WEB', 'CD', 'Vinyl')": 27, // + the 5 music formats (phase 8); 3 of the v0.2.1 video formats are new, x265 (HD) is the imported one; of v0.4.5's, Interpolated is new and Upscaled the imported one
		"SELECT COUNT(*) FROM indexers":                   5,
		"SELECT COUNT(*) FROM indexers WHERE enabled = 1": 4,
		"SELECT COUNT(*) FROM download_clients":           2,
		"SELECT COUNT(*) FROM remote_path_mappings":       1,
		"SELECT COUNT(*) FROM films WHERE profile_id = (SELECT id FROM quality_profiles WHERE name = 'Kids')": 12,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'series' AND outcome = 'carried'":                    86,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'artist' AND outcome = 'carried'":                    57,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'user' AND outcome = 'carried'":                      4,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'request' AND outcome = 'carried'":                   41,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'subtitle_profile' AND outcome = 'carried'":          1,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'film' AND outcome = 'imported'":                     412,
		"SELECT COUNT(*) FROM root_folders WHERE kind IN ('film','tv','music')":                               3,
	} {
		if got := countRows(t, d, q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
	// v0.2.1: the import replaces the unused HD-1080p with Radarr's, which
	// has no minimum seeders of its own, so the profile keeps its 20.
	if n := countRows(t, d, "SELECT COUNT(*) FROM migrate_items WHERE kind = 'profile' AND title = 'HD-1080p' AND reason LIKE 'replaced StayArrwhile%'"); n == 0 {
		t.Error("the import didn't replace StayArrwhile's unused HD-1080p")
	}
	if got := countRows(t, d, "SELECT min_seeders FROM quality_profiles WHERE name = 'HD-1080p'"); got != 20 {
		t.Errorf("HD-1080p min seeders after the import = %d, want 20", got)
	}
	// Item 169: the carried series come in before the carried artists. The
	// migrate pool runs one job at a time, and with the artists queued
	// first (57 here, every album's files linked), "Moved in" was followed
	// by a wait before any series was in the library: Series looked empty
	// for that long (main's Full on cf5716f, phase 4 in lane 1).
	var jobList []map[string]any
	expect200 := c.do("GET", "/api/v1/system/jobs?limit=200", nil, &jobList)
	queued := map[string]float64{}
	for _, j := range jobList {
		if k, _ := j["kind"].(string); k == "migrate_series" || k == "migrate_artists" {
			if _, seen := queued[k]; !seen || j["id"].(float64) < queued[k] {
				queued[k] = j["id"].(float64)
			}
		}
	}
	if expect200 != http.StatusOK || queued["migrate_series"] == 0 || queued["migrate_artists"] == 0 ||
		queued["migrate_series"] > queued["migrate_artists"] {
		t.Errorf("the series job should be queued before the artists job: %v (%d)", queued, expect200)
	}
	// Phase 4: the carried series come in from the ledger, files linked in
	// place (they are checked against the disk below like the films).
	// The job that brings them in says when it is done. A flat 30 seconds
	// for "86 series consumed" ran out once on a starved machine (stress
	// run, seed 765498466188), with nothing to say whether the job was slow,
	// waiting to retry or stuck.
	waitJobDone(t, c, "migrate_series", 15*time.Minute)
	if n := countRows(t, d, "SELECT COUNT(*) FROM migrate_items WHERE kind = 'series' AND consumed_at > 0"); n != 86 {
		t.Fatalf("the series job finished with %d of 86 carried series brought in", n)
	}
	for q, want := range map[string]int{
		"SELECT COUNT(*) FROM series": 86,
		"SELECT COUNT(*) FROM series WHERE profile_id = (SELECT id FROM quality_profiles WHERE name = 'HD-1080p')":  77,
		"SELECT COUNT(*) FROM series WHERE profile_id = (SELECT id FROM quality_profiles WHERE name = 'UHD-2160p')": 9,
		"SELECT COUNT(*) FROM media_files WHERE kind = 'episode'":                                                   countRows(t, d, "SELECT COUNT(*) FROM episodes WHERE file_id IS NOT NULL"),
		"SELECT COUNT(*) FROM episodes e JOIN media_files m ON m.id = e.file_id WHERE m.item_id != e.series_id":     0,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'naming' AND app = 'sonarr' AND consumed_at = 0":           0,
	} {
		if got := countRows(t, d, q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
	if n := countRows(t, d, "SELECT COUNT(*) FROM media_files WHERE kind = 'episode'"); n == 0 {
		t.Error("no episode files were linked")
	}
	// v0.3.2: "your copy" of the files Radarr and Sonarr brought over shows
	// their reading of each file (filefacts_test.go).
	checkMigratedCopies(t, c, d)
	// Phase 6: the carried Seerr users (Sam, Mia, Theo; H is the owner),
	// their quotas and all 41 requests come in.
	// A request that couldn't be saved while another job held the write
	// lock waits for the request sync's retry (30 s later; field notes
	// item 26), so allow for one retry, more under the race detector.
	seerrWait := 75 * time.Second
	if raceEnabled {
		seerrWait *= 3
	}
	waitFor(t, "the carried Seerr requests to come in", seerrWait, func() bool {
		return countRows(t, d, "SELECT COUNT(*) FROM migrate_items WHERE kind IN ('user', 'request') AND consumed_at > 0") == 45
	})
	// If a request is missing, say why each carried item wasn't brought in.
	// This failed now and then under -race on a loaded machine (v0.1.4 CI).
	if countRows(t, d, "SELECT COUNT(*) FROM requests") != 41 {
		if rows, err := d.SQL.QueryContext(context.Background(), `SELECT kind, source_id, reason FROM migrate_items
			WHERE kind IN ('user', 'request') AND reason NOT LIKE 'brought in%' AND reason NOT LIKE 'mapped to%'`); err == nil {
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var kind, id, why string
				if err := rows.Scan(&kind, &id, &why); err != nil {
					t.Logf("a carried Seerr item couldn't be read: %v", err)
					continue
				}
				t.Logf("carried Seerr %s %s: %s", kind, id, why)
			}
			if err := rows.Err(); err != nil {
				t.Logf("the carried Seerr items stopped part-way: %v", err)
			}
		}
		for _, l := range strings.Split(h.logs.String(), "\n") {
			if strings.Contains(l, `"level":"WARN"`) || strings.Contains(l, `"level":"ERROR"`) {
				t.Log(l)
			}
		}
	}
	for q, want := range map[string]int{
		"SELECT COUNT(*) FROM users": 4,
		"SELECT COUNT(*) FROM users WHERE role = 'member' AND auth_source != 'local'": 3,
		"SELECT COUNT(*) FROM requests":                                               41,
		"SELECT COUNT(*) FROM requests WHERE source = 'seerr' AND seerr_id > 0":       41,
		"SELECT COUNT(*) FROM quotas q JOIN users u ON u.id = q.user_id WHERE u.display_name = 'Sam' AND ((q.kind = 'film' AND q.lim = 3) OR (q.kind = 'series' AND q.lim = 2)) AND q.period_days = 7": 2,
	} {
		if got := countRows(t, d, q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
	// Phase 7: Bazarr's "English + Welsh" language profile becomes a
	// subtitle profile; every film and series used it, so it is the default.
	waitFor(t, "the carried Bazarr profile to come in", 30*time.Second, func() bool {
		return countRows(t, d, "SELECT COUNT(*) FROM migrate_items WHERE kind IN ('subtitle_profile', 'subtitle_assignments') AND consumed_at > 0") == 3
	})
	if n := countRows(t, d, `SELECT COUNT(*) FROM subtitle_profiles WHERE name = 'English + Welsh' AND languages_json = '["en","cy"]' AND forced = 'no' AND hearing_impaired = 'avoid'`); n != 1 {
		t.Errorf("subtitle profile English + Welsh = %d", n)
	}
	sub, _ := h.app.Subtitles.LoadSettings(context.Background())
	if p, err := h.app.Subtitles.GetProfile(context.Background(), sub.DefaultProfileID); err != nil || p.Name != "English + Welsh" {
		t.Errorf("default subtitle profile = %+v %v", p, err)
	}
	var someFilm, someSeries int64
	_ = d.SQL.QueryRow("SELECT id FROM films LIMIT 1").Scan(&someFilm)
	_ = d.SQL.QueryRow("SELECT id FROM series LIMIT 1").Scan(&someSeries)
	var item map[string]any
	c.must("GET", fmt.Sprintf("/api/v1/subtitles/items/series/%d", someSeries), nil, &item, http.StatusOK)
	if a := item["assignment"].(map[string]any); a["source"] != "default" || a["profile"].(map[string]any)["name"] != "English + Welsh" {
		t.Errorf("series subtitles = %v", a)
	}
	c.must("GET", fmt.Sprintf("/api/v1/subtitles/items/film/%d", someFilm), nil, &item, http.StatusOK)
	if a := item["assignment"].(map[string]any); a["profile"].(map[string]any)["name"] != "English + Welsh" {
		t.Errorf("film subtitles = %v", a)
	}
	// Phase 8: the carried Lidarr artists come in with their albums
	// (monitored as in Lidarr) and track files linked in place; "Standard"
	// maps to Albums + EPs and Lidarr's "Lossless" to StayArrwhile's.
	waitFor(t, "the carried Lidarr artists to come in", 30*time.Second, func() bool {
		return countRows(t, d, "SELECT COUNT(*) FROM migrate_items WHERE kind IN ('artist', 'music_profile', 'metadata_profile') AND consumed_at > 0") == 59
	})
	for q, want := range map[string]int{
		"SELECT COUNT(*) FROM artists":                                                                57,
		"SELECT COUNT(*) FROM albums":                                                                 118,
		"SELECT COUNT(*) FROM albums WHERE monitored = 1":                                             118,
		"SELECT COUNT(*) FROM media_files WHERE kind = 'track'":                                       234,
		"SELECT COUNT(*) FROM media_files m JOIN albums a ON a.id = m.item_id WHERE m.kind = 'track'": 234,
		"SELECT COUNT(*) FROM artists WHERE metadata_profile_id = (SELECT id FROM metadata_profiles WHERE name = 'Albums + EPs')":                                 57,
		"SELECT COUNT(*) FROM artists WHERE profile_id = (SELECT id FROM quality_profiles WHERE name = 'Lossless' AND kind = 'music')":                            57,
		"SELECT COUNT(*) FROM artists WHERE mbid = '00000000-0000-4000-9000-000000000001' AND name = 'The Northern Arc' AND path LIKE '%/music/The Northern Arc'": 1,
		"SELECT COUNT(*) FROM media_files WHERE kind = 'track' AND quality_id = 306":                                                                              234, // Lidarr's FLAC
	} {
		if got := countRows(t, d, q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
	// Titles come from the library; with no TMDB key in this test, requests
	// for titles outside it keep a placeholder until a key is added.
	h.app.Requests.FillTitles(context.Background(), 100)
	outside := countRows(t, d, "SELECT COUNT(*) FROM requests WHERE NOT EXISTS (SELECT 1 FROM films WHERE films.tmdb_id = requests.tmdb_id) AND NOT EXISTS (SELECT 1 FROM series WHERE series.tmdb_id = requests.tmdb_id)")
	if got := countRows(t, d, "SELECT COUNT(*) FROM requests WHERE title LIKE 'TMDB %' OR title LIKE 'Unknown title (TMDB %)'"); got != outside {
		t.Errorf("placeholder titles = %d, want %d (the requests for titles outside the library)", got, outside)
	}
	// Nothing on disk changed: same files, same bytes, same mtimes.
	after := diskState(t, media)
	if len(after) != len(before) {
		t.Fatalf("disk had %d files, now %d", len(before), len(after))
	}
	for p, b := range before {
		if a, ok := after[p]; !ok || a != b {
			t.Fatalf("%s changed: %+v → %+v", p, b, a)
		}
	}
	// The old apps only saw GETs.
	if m := rec.Methods(); len(m) != 1 || m["GET"] == 0 {
		t.Fatalf("old apps saw %v", m)
	}
	if done.Report.Safety.WritesToOldApps != 0 || done.Report.Safety.RequestsToOldApps == 0 {
		t.Fatalf("safety %+v", done.Report.Safety)
	}
	// A second import of the same stack changes nothing.
	c.must("POST", "/api/v1/migrate/scan", nil, nil, http.StatusAccepted)
	v2 := waitRun(t, c, "/api/v1/migrate/latest", func(x runView) bool { return x.ID != v.ID && x.Status == "planned" }, 30*time.Second)
	c.must("POST", fmt.Sprintf("/api/v1/migrate/runs/%d/start", v2.ID), map[string]any{"conflicts": map[string]string{}, "roots": rootsFor(media)}, nil, http.StatusAccepted)
	waitRun(t, c, fmt.Sprintf("/api/v1/migrate/runs/%d", v2.ID), func(v runView) bool { return v.Status == "done" }, 60*time.Second)
	if n := countRows(t, d, "SELECT COUNT(*) FROM films"); n != 412 {
		t.Errorf("after a second import, films = %d", n)
	}
	if n := countRows(t, d, "SELECT COUNT(*) FROM media_files WHERE kind = 'film'"); n != 409 {
		t.Errorf("after a second import, files = %d", n)
	}
	// The report downloads as JSON.
	req, _ := http.NewRequest("GET", h.srv.URL+fmt.Sprintf("/api/v1/migrate/runs/%d/report", v.ID), nil)
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if cd := resp.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") {
		t.Errorf("report disposition %q", cd)
	}

	// Field notes item 9: indexers brought over as Prowlarr's feed are
	// marked, with the direct connection to add instead, and Health warns
	// while any enabled one depends on Prowlarr.
	var ixs []struct {
		Name            string
		Enabled         bool
		ThroughProwlarr *struct {
			ProwlarrURL string
			ProwlarrID  int
			Replace     *struct{ Name, Kind, DefinitionID, URL, APIPath string }
		}
	}
	c.must("GET", "/api/v1/indexers", nil, &ixs, http.StatusOK)
	through, replaceable := 0, 0
	for _, ix := range ixs {
		if ix.ThroughProwlarr == nil {
			continue
		}
		through++
		if !strings.EqualFold(ix.ThroughProwlarr.ProwlarrURL, urls["prowlarr"]) {
			t.Errorf("%s: Prowlarr URL %q, want %q", ix.Name, ix.ThroughProwlarr.ProwlarrURL, urls["prowlarr"])
		}
		if r := ix.ThroughProwlarr.Replace; r != nil {
			replaceable++
			if (r.Kind == "newznab" || r.Kind == "torznab") && (r.URL == "" || strings.Contains(r.URL, urls["prowlarr"])) {
				t.Errorf("%s: a direct replacement must point at the site, got %+v", ix.Name, r)
			}
			if strings.Contains(r.Name, "(Prowlarr)") {
				t.Errorf("replacement name %q", r.Name)
			}
		}
	}
	if through != 5 || replaceable < 3 {
		t.Errorf("through Prowlarr = %d (replaceable %d), want 5 (3+): %+v", through, replaceable, ixs)
	}
	h.app.Health.RunProbes(context.Background())
	found := false
	for _, ch := range h.app.Health.Checks(context.Background()) {
		if ch.ID == "indexers-prowlarr" && strings.HasPrefix(ch.Title, "4 indexers read through Prowlarr") && ch.Href == "/indexers" {
			found = true
		}
	}
	if !found {
		t.Errorf("no Prowlarr health warning: %+v", h.app.Health.Checks(context.Background()))
	}
}

// TestImportResumesAfterKill kills the server process (SIGKILL on Linux,
// TerminateProcess on Windows) partway through the films and starts it
// again: the import finishes with no duplicates.
func TestImportResumesAfterKill(t *testing.T) {
	if testing.Short() {
		t.Skip("starts child processes")
	}
	dir := t.TempDir()
	media := filepath.Join(dir, "media")
	if _, err := migratetest.MakeDisk(media, migratetest.Primary); err != nil {
		t.Fatal(err)
	}
	urls, _ := fakeArr(t, migratetest.Primary)
	start := func() (*exec.Cmd, string) {
		_ = os.Remove(filepath.Join(dir, "addr"))
		cmd := exec.Command(os.Args[0], "-test.run=^$") //nolint:gosec // the test binary itself
		cmd.Env = append(os.Environ(), "STAYARR_TEST_CHILD_DIR="+dir)
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 600; i++ {
			if b, err := os.ReadFile(filepath.Join(dir, "addr")); err == nil {
				return cmd, "http://" + string(b)
			}
			time.Sleep(50 * time.Millisecond)
		}
		_ = cmd.Process.Kill()
		t.Fatal("child didn't start")
		return nil, ""
	}
	cmd, base := start()
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	c := newRC(t, base)
	c.must("POST", "/api/v1/setup/owner", map[string]any{"displayName": "H", "username": "owner", "password": ownerPassword}, nil, http.StatusCreated)
	c.must("PUT", "/api/v1/migrate/sources", sourcesBody(urls), nil, http.StatusOK)
	c.must("POST", "/api/v1/migrate/scan", nil, nil, http.StatusAccepted)
	v := waitRun(t, c, "/api/v1/migrate/latest", func(v runView) bool { return v.Status == "planned" }, 60*time.Second)
	dec := map[string]any{"conflicts": map[string]string{}, "roots": rootsFor(media)}
	c.must("POST", fmt.Sprintf("/api/v1/migrate/runs/%d/start", v.ID), dec, nil, http.StatusAccepted)
	// Let it get well into the films (15 ms each), then pull the plug.
	path := fmt.Sprintf("/api/v1/migrate/runs/%d", v.ID)
	waitRun(t, c, path, func(v runView) bool {
		return strings.HasPrefix(v.Progress.Step, "Films · ") && filmNo(v.Progress.Step) >= 60
	}, 120*time.Second)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_, _ = cmd.Process.Wait()

	d, err := db.Open(context.Background(), filepath.Join(dir, "stayarrwhile.db"))
	if err != nil {
		t.Fatal(err)
	}
	partial := countRows(t, d, "SELECT COUNT(*) FROM films")
	_ = d.Close()
	if partial == 0 || partial >= 412 {
		t.Fatalf("killed with %d films imported; want a partial import", partial)
	}

	// Restart: the interrupted job is queued again and resumes.
	cmd, base = start()
	c = newRC(t, base)
	c.must("POST", "/api/v1/auth/login", map[string]any{"username": "owner", "password": ownerPassword}, nil, http.StatusOK)
	done := waitRun(t, c, path, func(v runView) bool { return v.Status == "done" || v.Status == "failed" }, 180*time.Second)
	if done.Status != "done" {
		t.Fatalf("resumed run: %+v", done)
	}
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()

	d, err = db.Open(context.Background(), filepath.Join(dir, "stayarrwhile.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for q, want := range map[string]int{
		"SELECT COUNT(*) FROM films":                                                                              412,
		"SELECT COUNT(DISTINCT tmdb_id) FROM films":                                                               412,
		"SELECT COUNT(*) FROM media_files WHERE kind = 'film'":                                                    409,
		"SELECT COUNT(DISTINCT path) FROM media_files WHERE kind = 'film'":                                        409,
		"SELECT COUNT(*) FROM films WHERE file_id IS NOT NULL":                                                    409,
		"SELECT COUNT(*) FROM custom_formats WHERE name NOT IN ('24-bit', '96 kHz and up', 'WEB', 'CD', 'Vinyl')": 27, // as above
		"SELECT COUNT(*) FROM indexers":                                                                           5,
		"SELECT COUNT(*) FROM download_clients":                                                                   2,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'film'":                                                  412,
		"SELECT COUNT(*) FROM migrate_items WHERE kind = 'series'":                                                86,
		"SELECT COUNT(*) FROM item_tags WHERE item_kind = 'film'":                                                 94,
		"SELECT COUNT(*) FROM media_files m JOIN films f ON f.file_id = m.id WHERE m.item_id != f.id":             0,
	} {
		if got := countRows(t, d, q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
	t.Logf("killed after %d of 412 films; resumed to 412 with no duplicates", partial)
}

func filmNo(step string) int {
	var n int
	_, _ = fmt.Sscanf(strings.TrimPrefix(step, "Films · "), "%d", &n)
	return n
}

// TestImportSecretsStayEncrypted: keys typed in for the old apps and keys
// read from them (an old Prowlarr and Radarr return them in clear) are
// stored encrypted, never logged, and never shown back.
func TestImportSecretsStayEncrypted(t *testing.T) {
	dir := t.TempDir()
	media := filepath.Join(dir, "media")
	if _, err := migratetest.MakeDisk(media, migratetest.Older); err != nil {
		t.Fatal(err)
	}
	urls, _ := fakeArr(t, migratetest.Older)
	h := bootWith(t, dir, func(o *app.Options) { o.UnguardedHTTP, o.MigrateRate = true, 1e6 })
	createOwner(t, h.client())
	c := newRC(t, h.srv.URL)
	c.must("POST", "/api/v1/auth/login", map[string]any{"username": "owner", "password": ownerPassword}, nil, http.StatusOK)
	var src struct {
		Apps []struct {
			Kind, KeyLast4 string
		}
	}
	c.must("PUT", "/api/v1/migrate/sources", sourcesBody(urls), &src, http.StatusOK)
	c.must("POST", "/api/v1/migrate/scan", nil, nil, http.StatusAccepted)
	v := waitRun(t, c, "/api/v1/migrate/latest", func(v runView) bool { return v.Status == "planned" }, 30*time.Second)
	c.must("POST", fmt.Sprintf("/api/v1/migrate/runs/%d/start", v.ID), map[string]any{"conflicts": map[string]string{}, "roots": rootsFor(media)}, nil, http.StatusAccepted)
	waitRun(t, c, fmt.Sprintf("/api/v1/migrate/runs/%d", v.ID), func(v runView) bool { return v.Status == "done" }, 60*time.Second)

	secretsList := []string{"qbit-fixture-password-4417", "sabfixturekey00000000000000000a1", "harbourkey000000000000000000000001",
		"gullkey000000000000000000000002", "seerr-own-key-is-dropped-from-snapshots"}
	for _, k := range migrate.Kinds {
		secretsList = append(secretsList, migratetest.Key(string(k)))
	}
	// Imported keys work: the indexer key decrypts to the old app's value.
	var ref string
	if err := h.app.DB.SQL.QueryRow("SELECT secret_ref FROM indexers WHERE name = 'Harbour'").Scan(&ref); err != nil {
		t.Fatal(err)
	}
	if got, err := h.app.Secrets.Get(context.Background(), ref); err != nil || got != "harbourkey000000000000000000000001" {
		t.Fatalf("Harbour key = %q, %v", got, err)
	}
	var page map[string]any
	c.must("GET", "/api/v1/migrate/latest", nil, &page, http.StatusOK)
	srcJSON, _ := json.Marshal(src)
	pageJSON, _ := json.Marshal(page)
	_ = h.app.DB.SQL.Exec // keep the pool open while the files are read
	var dbBytes []byte
	for _, f := range []string{"stayarrwhile.db", "stayarrwhile.db-wal"} {
		b, _ := os.ReadFile(filepath.Join(dir, f)) //nolint:gosec // test temp dir
		dbBytes = append(dbBytes, b...)
	}
	logs := h.logs.String()
	for _, s := range secretsList {
		for where, hay := range map[string]string{"logs": logs, "sources API": string(srcJSON), "import API": string(pageJSON), "database file": string(dbBytes)} {
			if strings.Contains(hay, s) {
				t.Errorf("%s holds a secret in plain text (%.6s…)", where, s)
			}
		}
	}
	for _, a := range src.Apps {
		if a.KeyLast4 == "" || len(a.KeyLast4) != 4 {
			t.Errorf("%s keyLast4 = %q", a.Kind, a.KeyLast4)
		}
	}
}
