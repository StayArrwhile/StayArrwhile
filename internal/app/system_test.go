package app_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/backup"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
)

// buildOnly builds the app on dir without starting its workers, so the
// database holds still while it is measured.
func buildOnly(t *testing.T, dir, version string) *app.App {
	t.Helper()
	cfg := config.Defaults()
	cfg.ConfigDir = dir
	cfg.MediaDir = filepath.Join(dir, "media")
	a, err := app.Build(context.Background(), cfg, app.Options{Version: version, Web: webFS, Stdout: io.Discard,
		Argon: &auth.Argon2Params{Memory: 1024, Time: 1, Threads: 1}, MusicBrainzURL: "http://127.0.0.1:9", CoverArtURL: "http://127.0.0.1:9"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func (c *client) raw(method, path, ctype string, body []byte) (*http.Response, []byte) {
	c.h.t.Helper()
	req, _ := http.NewRequest(method, c.h.srv.URL+path, bytes.NewReader(body))
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", c.h.srv.URL)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.h.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return resp, b
}

// TestBackupWipeRestore is the phase 9 checklist item: a synthetic library
// (films, files, profiles, an indexer, a client and their secrets) is
// backed up, the config folder is wiped, a fresh install restores the
// downloaded backup, and every table comes back with the same rows and
// checksums. The restored install signs in with the old password and still
// opens its secrets.
func TestBackupWipeRestore(t *testing.T) {
	w := newFilmWorld(t, nil, nil)
	seedFilms(t, w.h, 2500)
	dir := w.h.dir
	w.h.shutdown()

	// The library as it stands, measured with nothing running.
	a := buildOnly(t, dir, "test")
	ctx := context.Background()
	before, err := backup.Checksums(ctx, a.DB.SQL)
	if err != nil {
		t.Fatal(err)
	}
	info, _, err := a.Backups.Take(ctx, backup.KindManual, "")
	if err != nil {
		t.Fatal(err)
	}
	if d := backup.Diff(before, info.Tables); len(d) > 0 {
		t.Fatalf("the backup doesn't match the live database: %v", d)
	}
	var films, files, secrets int64
	for _, tb := range before {
		switch tb.Name {
		case "films":
			films = tb.Rows
		case "media_files":
			files = tb.Rows
		case "secrets":
			secrets = tb.Rows
		}
	}
	if films < 2500 || files < 800 || secrets < 3 {
		t.Fatalf("synthetic library too small: %d films, %d files, %d secrets", films, files, secrets)
	}
	zipBytes, err := os.ReadFile(filepath.Join(dir, "backups", info.Name))
	if err != nil {
		t.Fatal(err)
	}
	a.Close()

	// Wipe: the whole config folder goes, database, key and backups.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}

	// A fresh install, still in first-run setup, takes the uploaded backup.
	h := boot(t, dir)
	c := h.client()
	resp, body := c.raw("POST", "/api/v1/system/backups/upload", "application/zip", zipBytes)
	if resp.StatusCode != http.StatusCreated || !strings.Contains(string(body), `"kind":"uploaded"`) {
		t.Fatalf("upload = %d %s", resp.StatusCode, body)
	}
	var list struct {
		Items []struct{ Name, Kind string }
	}
	// Listing needs a signed-in admin; during setup there is none.
	expect(t, c.do("GET", "/api/v1/system/backups", nil, nil), http.StatusUnauthorized)
	entries, _ := os.ReadDir(filepath.Join(dir, "backups"))
	var uploaded string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), "-uploaded.zip") {
			uploaded = e.Name()
		}
	}
	if uploaded == "" {
		t.Fatal("the upload wasn't stored")
	}
	expect(t, c.do("POST", "/api/v1/system/backups/"+uploaded+"/restore", map[string]string{"confirm": "nope"}, nil), http.StatusUnprocessableEntity)
	var res struct {
		Restoring struct{ Name string }
		Safety    struct{ Name, Kind string }
	}
	expect(t, c.do("POST", "/api/v1/system/backups/"+uploaded+"/restore", map[string]string{"confirm": uploaded}, &res), http.StatusAccepted)
	if res.Safety.Kind != "safety" || res.Restoring.Name != uploaded {
		t.Fatalf("restore = %+v", res)
	}
	h.shutdown() // the restart the restore asked for

	// The restart swaps the backup in before the database opens.
	a = buildOnly(t, dir, "test")
	if a.Restored == nil || a.Restored.TakenAt != info.TakenAt {
		t.Fatalf("restored = %+v", a.Restored)
	}
	after, err := backup.Checksums(ctx, a.DB.SQL)
	if err != nil {
		t.Fatal(err)
	}
	if d := backup.Diff(before, after); len(d) > 0 {
		t.Fatalf("the restored library differs: %v", d)
	}
	t.Logf("restored %d tables, %d rows identical (%d films, %d files, %d secrets)", len(after), info.Rows(), films, files, secrets)
	a.Close()

	// And it runs: the old owner signs in, the secrets open, both backups
	// (the uploaded one and the safety one) are listed.
	h = boot(t, dir)
	c = h.client()
	expect(t, c.do("POST", "/api/v1/auth/login", map[string]string{"username": "owner", "password": ownerPassword}, nil), http.StatusOK)
	var page struct{ Total int }
	expect(t, c.do("GET", "/api/v1/films?limit=1", nil, &page), http.StatusOK)
	if int64(page.Total) != films {
		t.Fatalf("films after restore = %d, want %d", page.Total, films)
	}
	var tm map[string]any
	expect(t, c.do("GET", "/api/v1/settings/tmdb", nil, &tm), http.StatusOK)
	if tm["configured"] != true || tm["last4"] != "cdef" {
		t.Fatalf("tmdb after restore = %v", tm)
	}
	expect(t, c.do("GET", "/api/v1/system/backups", nil, &list), http.StatusOK)
	kinds := map[string]bool{}
	for _, b := range list.Items {
		kinds[b.Kind] = true
	}
	if !kinds["uploaded"] || !kinds["safety"] {
		t.Fatalf("backups after restore = %+v", list.Items)
	}

	// The owner can also restore from the running app: here the safety
	// backup (the empty fresh install) comes back, and the start that
	// applied it says so on System.
	var safety string
	for _, b := range list.Items {
		if b.Kind == "safety" {
			safety = b.Name
		}
	}
	expect(t, c.do("POST", "/api/v1/system/backups/"+safety+"/restore", map[string]string{"confirm": safety}, nil), http.StatusAccepted)
	h.shutdown()
	h = boot(t, dir)
	c = h.client()
	var setup map[string]any
	expect(t, c.do("GET", "/api/v1/setup/status", nil, &setup), http.StatusOK)
	if setup["needsOwner"] != true {
		t.Fatalf("after restoring the fresh install's safety backup, setup = %v", setup)
	}
	if h.app.Restored == nil || h.app.Restored.Kind != "safety" {
		t.Fatalf("restored = %+v", h.app.Restored)
	}
	checks := h.app.Health.Checks(context.Background())
	found := false
	for _, ch := range checks {
		if ch.ID == "restored" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no 'restored' health row: %v", checks)
	}
}

// TestPreUpdateBackupOnVersionChange checks that a new version backs the
// database up before its migrations run, and that the same version
// starting again doesn't. The versions are the 0.x ones real builds report:
// the v0.1.0 tag, then a build after it (git describe).
func TestPreUpdateBackupOnVersionChange(t *testing.T) {
	dir := t.TempDir()
	a := buildOnly(t, dir, "v0.1.0")
	if a.PreUpdateBackup != "" {
		t.Fatalf("a new install took a pre-update backup: %s", a.PreUpdateBackup)
	}
	ctx := context.Background()
	latest, _ := a.DB.SchemaVersion(ctx)
	// Pretend this database is from before the newest migration (schema
	// one lower), as an older release would have left it.
	if err := a.DB.RollbackLast(ctx); err != nil {
		t.Fatal(err)
	}
	a.Close()

	a = buildOnly(t, dir, "v0.1.0")
	if a.PreUpdateBackup != "" {
		t.Fatalf("the same version took a pre-update backup: %s", a.PreUpdateBackup)
	}
	if v, _ := a.DB.SchemaVersion(ctx); v != latest {
		t.Fatalf("schema = %d, want %d after migrating", v, latest)
	}
	if err := a.DB.RollbackLast(ctx); err != nil {
		t.Fatal(err)
	}
	// The schema one migration lower: not latest-1, as the numbers can have
	// gaps while the v0.4.3 lanes land.
	before, _ := a.DB.SchemaVersion(ctx)
	a.Close()

	a = buildOnly(t, dir, "v0.1.0-3-g1a2b3c4")
	defer a.Close()
	if a.PreUpdateBackup == "" {
		t.Fatal("no pre-update backup on a version change")
	}
	m, err := backup.ReadManifest(filepath.Join(dir, "backups", a.PreUpdateBackup))
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != backup.KindPreUpdate || m.Schema != before || m.Note != "Before v0.1.0-3-g1a2b3c4 (was v0.1.0)" {
		t.Fatalf("pre-update manifest = kind %s schema %d note %q; want schema %d (taken before migrating)", m.Kind, m.Schema, m.Note, before)
	}
	if v, _ := a.DB.SchemaVersion(ctx); v != latest {
		t.Fatalf("schema after = %d", v)
	}
	if v, _ := backup.RecordedVersion(ctx, a.DB.SQL); v != "v0.1.0-3-g1a2b3c4" {
		t.Fatalf("recorded version = %q", v)
	}
}

// TestBackupRolesAndRestartLoop checks who may do what with backups, and
// that "Back up now" runs as a job with a manual kind.
func TestBackupRolesAndRestartLoop(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)
	var job struct {
		ID int64
	}
	expect(t, c.do("POST", "/api/v1/system/backups", nil, &job), http.StatusAccepted)
	waitFor(t, "the manual backup", 20*time.Second, func() bool {
		var j map[string]any
		c.do("GET", "/api/v1/system/jobs/"+jsonNum(float64(job.ID)), nil, &j)
		return j["status"] == "done"
	})
	var list struct {
		Keep       int
		CanRestore bool
		Items      []struct{ Name, Kind string }
		Schedule   map[string]any
	}
	expect(t, c.do("GET", "/api/v1/system/backups", nil, &list), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].Kind != "manual" || list.Keep != 14 || !list.CanRestore || list.Schedule["kind"] != "backup" {
		t.Fatalf("list = %+v", list)
	}
	name := list.Items[0].Name
	resp, body := c.raw("GET", "/api/v1/system/backups/"+name+"/download", "", nil)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/zip" || !bytes.HasPrefix(body, []byte("PK")) {
		t.Fatalf("download = %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	expect(t, c.do("GET", "/api/v1/system/backups/..%2Fsecret.key/download", nil, nil), http.StatusNotFound)

	// An admin sees the list but can't download, restore or delete.
	admin := memberParams()
	admin.Role = "admin"
	admin.Username = "ada"
	u, err := h.app.DB.Q.CreateUser(context.Background(), admin)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := h.app.Auth.NewSession(context.Background(), u.ID, "127.0.0.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	ac := h.client()
	ac.http.Jar.SetCookies(mustURL(h.srv.URL), []*http.Cookie{{Name: "stayarr_session", Value: tok, Path: "/"}})
	expect(t, ac.do("GET", "/api/v1/system/backups", nil, &list), http.StatusOK)
	if list.CanRestore {
		t.Fatal("an admin was told they can restore")
	}
	expect(t, ac.do("GET", "/api/v1/system/backups/"+name+"/download", nil, nil), http.StatusForbidden)
	expect(t, ac.do("POST", "/api/v1/system/backups/"+name+"/restore", map[string]string{"confirm": name}, nil), http.StatusForbidden)
	expect(t, ac.do("DELETE", "/api/v1/system/backups/"+name, nil, nil), http.StatusForbidden)
	r2, _ := ac.raw("POST", "/api/v1/system/backups/upload", "application/zip", body)
	if r2.StatusCode != http.StatusForbidden {
		t.Fatalf("admin upload = %d", r2.StatusCode)
	}

	// Keep N is a setting; a bad value is refused in words.
	expect(t, c.do("PUT", "/api/v1/system/settings", map[string]any{"backupKeep": 0, "updateCheck": false, "updateUrl": ""}, nil), http.StatusUnprocessableEntity)
	expect(t, c.do("PUT", "/api/v1/system/settings", map[string]any{"backupKeep": 3, "updateCheck": true, "updateUrl": ""}, nil), http.StatusUnprocessableEntity)
	var ss map[string]any
	expect(t, c.do("PUT", "/api/v1/system/settings", map[string]any{"backupKeep": 3, "updateCheck": false, "updateUrl": ""}, &ss), http.StatusOK)
	if ss["backupKeep"].(float64) != 3 {
		t.Fatalf("settings = %v", ss)
	}
	// The update check is off: nothing is fetched.
	expect(t, c.do("POST", "/api/v1/system/update", nil, nil), http.StatusConflict)

	expect(t, c.do("DELETE", "/api/v1/system/backups/"+name, nil, nil), http.StatusNoContent)
	expect(t, c.do("GET", "/api/v1/system/backups/"+name+"/download", nil, nil), http.StatusNotFound)
}

// TestRestartLeavesNoGoroutines runs the real Serve loop: start, ask for a
// restart, build again on the same folder, five times after two warm-up
// runs (one-off goroutines from the first start end later). Every service must
// stop with its context, so the goroutine count returns to where it was.
//
// It runs in a child process of this test binary (same flags, so -race
// carries over) with only this test in it. Counting goroutines in the
// shared binary also counted the ~1,200 left over from other tests winding
// down, which failed CI now and then by +3 (v0.2.1, v0.2.2) with no leak.
func TestRestartLeavesNoGoroutines(t *testing.T) {
	if os.Getenv(restartChildEnv) != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestRestartLeavesNoGoroutines$", "-test.count=1", "-test.v") //nolint:gosec // this test binary
		cmd.Env = append(os.Environ(), restartChildEnv+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil || !strings.Contains(string(out), "--- PASS: TestRestartLeavesNoGoroutines") {
			t.Fatalf("the restart check in its own process failed (%v):\n%s", err, out)
		}
		return
	}
	dir := t.TempDir()
	cfg := config.Defaults()
	cfg.ConfigDir = dir
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.Bind, cfg.Port = "127.0.0.1", 0
	opts := app.Options{Version: "test", Web: webFS, Stdout: io.Discard, Argon: &auth.Argon2Params{Memory: 1024, Time: 1, Threads: 1},
		MusicBrainzURL: "http://127.0.0.1:9", CoverArtURL: "http://127.0.0.1:9"}
	runOnce := func() {
		a, err := app.Build(context.Background(), cfg, opts)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- a.Serve(context.Background()) }()
		time.Sleep(300 * time.Millisecond)
		a.RequestRestart()
		select {
		case err := <-done:
			if err != app.ErrRestart {
				t.Fatalf("serve returned %v, want ErrRestart", err)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("serve didn't stop for the restart")
		}
		a.Close()
	}
	runOnce()
	runOnce()
	base := settledGoroutines()
	before := goroutineOrigins()
	for i := 0; i < 5; i++ {
		runOnce()
	}
	if got := settledGoroutines(); got > base+2 {
		// Say where the extra goroutines were started, to find the leak.
		var grew []string
		for origin, n := range goroutineOrigins() {
			if n > before[origin] {
				grew = append(grew, fmt.Sprintf("%+d %s", n-before[origin], origin))
			}
		}
		t.Fatalf("goroutines after 5 restarts = %d, before = %d; grew:\n%s", got, base, strings.Join(grew, "\n"))
	}
}

// restartChildEnv marks the child process TestRestartLeavesNoGoroutines runs in.
const restartChildEnv = "STAYARR_RESTART_TEST_CHILD"

// goroutineOrigins counts live goroutines by the function that started them.
func goroutineOrigins() map[string]int {
	buf := make([]byte, 1<<22)
	buf = buf[:runtime.Stack(buf, true)]
	out := map[string]int{}
	for _, g := range strings.Split(string(buf), "\n\n") {
		origin := "(main)"
		if i := strings.Index(g, "created by "); i >= 0 {
			origin = strings.SplitN(g[i+len("created by "):], "\n", 2)[0]
		}
		out[origin]++
	}
	return out
}

func settledGoroutines() int {
	n := 0
	for i := 0; i < 50; i++ {
		runtime.GC()
		time.Sleep(20 * time.Millisecond)
		m := runtime.NumGoroutine()
		if m == n {
			return m
		}
		n = m
	}
	return n
}

// TestUpdateCheckIsOptIn: a new install has the update check off and no
// releases address, and neither the daily job nor "Check now" fetches
// anything. Once the owner turns it on with an address, each check is one
// GET to that address: here a fake releases server, never a real one.
func TestUpdateCheckIsOptIn(t *testing.T) {
	var hits atomic.Int32
	releases := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"tag_name":"v9.9.9","html_url":"https://releases.invalid/v9.9.9","body":"Notes","published_at":"2026-11-20T10:00:00Z"}`)
	}))
	t.Cleanup(releases.Close)
	dir := t.TempDir()
	h := boot(t, dir)
	c := h.client()
	createOwner(t, c)

	var ss map[string]any
	expect(t, c.do("GET", "/api/v1/system/settings", nil, &ss), http.StatusOK)
	if ss["updateCheck"] != false || ss["updateUrl"] != "" {
		t.Fatalf("a new install's update settings = %v; want off, no address", ss)
	}
	if j := runJob(t, c, "update_check"); !strings.Contains(fmt.Sprint(j["message"]), "nothing was fetched") {
		t.Fatalf("update_check while off: %v", j["message"])
	}
	expect(t, c.do("POST", "/api/v1/system/update", nil, nil), http.StatusConflict)
	if n := hits.Load(); n != 0 {
		t.Fatalf("%d requests while the check was off", n)
	}

	expect(t, c.do("PUT", "/api/v1/system/settings", map[string]any{"backupKeep": 14, "updateCheck": true, "updateUrl": releases.URL}, nil), http.StatusOK)
	runJob(t, c, "update_check")
	var st map[string]any
	expect(t, c.do("GET", "/api/v1/system/update", nil, &st), http.StatusOK)
	// Which version is newer is TestNewer's (the harness runs as "test").
	if hits.Load() != 1 || st["latest"] != "v9.9.9" || st["enabled"] != true {
		t.Fatalf("after one check: %d requests, status %v", hits.Load(), st)
	}

	// Item 100: the result is kept across a restart, so System doesn't say
	// "not checked yet" for up to a day; nothing is fetched to know it.
	h.shutdown()
	c = c.on(boot(t, dir))
	var after map[string]any
	expect(t, c.do("GET", "/api/v1/system/update", nil, &after), http.StatusOK)
	if after["latest"] != "v9.9.9" || after["enabled"] != true || after["checkedAt"] != st["checkedAt"] || hits.Load() != 1 {
		t.Fatalf("after a restart: %d requests, status %v", hits.Load(), after)
	}
	var checks []map[string]any
	expect(t, c.do("GET", "/api/v1/system/health", nil, &checks), http.StatusOK)
	for _, hc := range checks {
		if hc["id"] == "updates" && strings.Contains(fmt.Sprint(hc["state"]), "Not checked") {
			t.Fatalf("after a restart the Updates row says %v", hc["state"])
		}
	}
}
