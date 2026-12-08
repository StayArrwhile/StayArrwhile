package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/app"
	"github.com/stayarrwhile/stayarrwhile/internal/auth"
	"github.com/stayarrwhile/stayarrwhile/internal/config"
)

const ownerPassword = "harbour lights at low water"

// syncBuffer collects log output from many goroutines.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

// KeepTail drops all but the last n bytes, freeing the rest (the soak
// test keeps memory readings free of its own log capture).
func (s *syncBuffer) KeepTail(n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.b.Len() <= n {
		return
	}
	tail := append([]byte(nil), s.b.Bytes()[s.b.Len()-n:]...)
	s.b = bytes.Buffer{}
	s.b.Write(tail)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type harness struct {
	t    *testing.T
	dir  string
	app  *app.App
	srv  *httptest.Server
	logs *syncBuffer
	stop context.CancelFunc
}

var webFS = fstest.MapFS{
	"index.html":        {Data: []byte("<!doctype html><html><head><!--stayarr-base--></head><body>app</body></html>")},
	"assets/app-abc.js": {Data: []byte("console.log(1)")},
}

// boot starts the full stack on dir (reuse dir to simulate a restart).
func boot(t *testing.T, dir string) *harness {
	t.Helper()
	return bootWith(t, dir, nil)
}

// bootWith is boot with extra options.
func bootWith(t *testing.T, dir string, more func(*app.Options)) *harness {
	t.Helper()
	return bootWithConfig(t, dir, nil, more)
}

// bootWithConfig is bootWith with a change to the configuration as well
// (what config.yaml or an environment variable would set).
func bootWithConfig(t *testing.T, dir string, conf func(*config.Config), more func(*app.Options)) *harness {
	t.Helper()
	cfg := config.Defaults()
	cfg.ConfigDir = dir
	cfg.MediaDir = filepath.Join(dir, "media")
	cfg.LogLevel = "debug"
	if conf != nil {
		conf(&cfg)
	}
	logs := &syncBuffer{}
	opts := app.Options{
		Version: "test", Web: webFS, Stdout: logs,
		Argon: &auth.Argon2Params{Memory: 1024, Time: 1, Threads: 1}, SelfTestStep: 30 * time.Millisecond,
		Heartbeat: 50 * time.Millisecond,
		// Never the real MusicBrainz or Cover Art Archive: a closed port
		// unless a test brings the fakes (phase 8).
		MusicBrainzURL: "http://127.0.0.1:9", CoverArtURL: "http://127.0.0.1:9",
		// Nor the real plex.tv: a test that starts a PIN without the fake
		// (householdWorld brings it) reached plex.tv's own API (v0.4.4).
		PlexTVURL: "http://127.0.0.1:9", PlexDiscoverURL: "http://127.0.0.1:9",
		// Schedules run only when a test runs them ("run now"), never by
		// themselves a minute after the app started: by then a test may be
		// in the middle of its own steps.
		ScheduleFirstRun: 30 * 24 * time.Hour,
	}
	if more != nil {
		more(&opts)
	}
	if opts.IndexerDefinitions == "" {
		opts.IndexerDefinitions = shippedDefinitions()
	}
	// Nor the machine's own disk: the free-space floor (100 GB) judged
	// against a runner's real free space refused every grab where it had
	// less (CI's hosted runners). Free space is 2 TB unless a test says.
	if opts.FreeSpace == nil {
		opts.FreeSpace = func(string) (int64, error) { return 2 << 40, nil }
	}
	a, err := app.Build(context.Background(), cfg, opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := a.StartWork(ctx); err != nil {
		t.Fatal(err)
	}
	h := &harness{t: t, dir: dir, app: a, srv: httptest.NewServer(a.API.Handler()), logs: logs, stop: cancel}
	name, _, _ := strings.Cut(t.Name(), "/")
	testLogs.Store(name, logs)
	t.Cleanup(h.shutdown)
	return h
}

func (h *harness) shutdown() {
	if h.srv == nil {
		return
	}
	h.srv.CloseClientConnections()
	h.srv.Close()
	h.stop()
	h.app.WaitWork()
	h.app.Close()
	h.srv = nil
}

type client struct {
	h    *harness
	http *http.Client
	key  string
}

func (h *harness) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{h: h, http: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// withJar returns a client sharing c's cookies but pointed at another server.
func (c *client) on(h *harness) *client { return &client{h: h, http: c.http, key: c.key} }

func (c *client) do(method, path string, body any, out any) *http.Response {
	c.h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.h.srv.URL+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", c.h.srv.URL)
	}
	if c.key != "" {
		req.Header.Set("X-Api-Key", c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.h.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	lastBody.Store(string(b))
	if out != nil && len(b) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			c.h.t.Fatalf("%s %s: decode %q: %v", method, path, b, err)
		}
	}
	return resp
}

func expect(t *testing.T, resp *http.Response, status int) {
	t.Helper()
	if resp.StatusCode != status {
		body, _ := lastBody.Load().(string)
		t.Fatalf("%s %s = %d, want %d: %.400s", resp.Request.Method, resp.Request.URL.Path, resp.StatusCode, status, body)
	}
}

func createOwner(t *testing.T, c *client) {
	t.Helper()
	var me map[string]any
	resp := c.do("POST", "/api/v1/setup/owner", map[string]any{
		"displayName": "H", "username": "owner", "email": "owner@home.lan", "password": ownerPassword,
	}, &me)
	expect(t, resp, http.StatusCreated)
	if me["role"] != "owner" {
		t.Fatalf("me = %v", me)
	}
}

func TestFirstRunSetupAndSessions(t *testing.T) {
	dir := t.TempDir()
	h := boot(t, dir)
	c := h.client()

	// A fresh database sends every page to /setup.
	resp := c.do("GET", "/films", nil, nil)
	expect(t, resp, http.StatusFound)
	if loc := resp.Header.Get("Location"); loc != "/setup" {
		t.Fatalf("redirect to %q", loc)
	}
	expect(t, c.do("GET", "/setup", nil, nil), http.StatusOK)
	var st map[string]any
	c.do("GET", "/api/v1/setup/status", nil, &st)
	if st["needsOwner"] != true {
		t.Fatalf("status = %v", st)
	}
	expect(t, c.do("GET", "/api/v1/auth/me", nil, nil), http.StatusUnauthorized)

	// Validation errors come back per field, in plain words.
	var prob map[string]any
	resp = c.do("POST", "/api/v1/setup/owner", map[string]any{"displayName": "H", "username": "owner", "password": "short"}, &prob)
	expect(t, resp, http.StatusUnprocessableEntity)
	if resp.Header.Get("Content-Type") != "application/problem+json" || prob["fix"] == nil {
		t.Fatalf("problem = %v", prob)
	}

	// Creating the owner signs you in.
	createOwner(t, c)
	expect(t, c.do("GET", "/api/v1/auth/me", nil, nil), http.StatusOK)
	expect(t, c.do("GET", "/films", nil, nil), http.StatusOK) // no more redirect
	// A second owner is refused.
	expect(t, h.client().do("POST", "/api/v1/setup/owner", map[string]any{
		"displayName": "X", "username": "x2", "password": "another long password",
	}, nil), http.StatusConflict)

	// Paths step: missing folders are reported, then created on request.
	media := filepath.Join(dir, "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatal(err)
	}
	var paths struct {
		Roots []struct {
			Path, Problem string
			Writable      bool
		}
		Previews struct{ Series, Film string }
		Media    map[string]any
	}
	expect(t, c.do("GET", "/api/v1/setup/paths", nil, &paths), http.StatusOK)
	if len(paths.Roots) != 3 || paths.Roots[0].Problem == "" {
		t.Fatalf("paths = %+v", paths)
	}
	if paths.Previews.Series != "Undertow (2025)/Season 02/Undertow - S02E04 - Harbour Lights [WEBDL-1080p].mkv" {
		t.Fatalf("series preview = %q", paths.Previews.Series)
	}
	in := map[string]any{
		"roots": []map[string]string{
			{"kind": "tv", "path": filepath.Join(media, "tv")},
			{"kind": "film", "path": filepath.Join(media, "films")},
			{"kind": "music", "path": filepath.Join(media, "music")},
		},
		"media": paths.Media,
	}
	expect(t, c.do("PUT", "/api/v1/setup/paths", in, nil), http.StatusUnprocessableEntity)
	in["createMissing"] = true
	expect(t, c.do("PUT", "/api/v1/setup/paths", in, &paths), http.StatusOK)
	for _, r := range paths.Roots {
		if !r.Writable {
			t.Fatalf("root not writable after create: %+v", r)
		}
	}
	expect(t, c.do("POST", "/api/v1/setup/complete", map[string]string{"libraryChoice": "empty"}, &st), http.StatusOK)
	if st["completed"] != true {
		t.Fatalf("after complete = %v", st)
	}

	// Sessions survive a restart.
	h.shutdown()
	h2 := boot(t, dir)
	c2 := c.on(h2)
	var me map[string]any
	expect(t, c2.do("GET", "/api/v1/auth/me", nil, &me), http.StatusOK)
	if me["displayName"] != "H" {
		t.Fatalf("me after restart = %v", me)
	}

	// Logout ends the session.
	expect(t, c2.do("POST", "/api/v1/auth/logout", nil, nil), http.StatusNoContent)
	expect(t, c2.do("GET", "/api/v1/auth/me", nil, nil), http.StatusUnauthorized)

	// And signing in again works.
	expect(t, c2.do("POST", "/api/v1/auth/login", map[string]string{"username": "owner", "password": ownerPassword}, nil), http.StatusOK)
	expect(t, c2.do("GET", "/api/v1/auth/me", nil, nil), http.StatusOK)
}

func TestLockoutAfterTenFailures(t *testing.T) {
	h := boot(t, t.TempDir())
	createOwner(t, h.client())
	c := h.client()
	for i := 0; i < 9; i++ {
		expect(t, c.do("POST", "/api/v1/auth/login", map[string]string{"username": "owner", "password": "nope nope nope"}, nil), http.StatusUnauthorized)
	}
	var prob map[string]any
	expect(t, c.do("POST", "/api/v1/auth/login", map[string]string{"username": "owner", "password": "nope nope nope"}, &prob), http.StatusLocked)
	if prob["retryAt"] == nil || !strings.Contains(prob["fix"].(string), "Wait until") {
		t.Fatalf("lock problem = %v", prob)
	}
	// The right password is refused while locked.
	expect(t, c.do("POST", "/api/v1/auth/login", map[string]string{"username": "owner", "password": ownerPassword}, nil), http.StatusLocked)
}

func TestAPIKeyAndRegenerate(t *testing.T) {
	h := boot(t, t.TempDir())
	owner := h.client()
	createOwner(t, owner)

	var secret struct{ Key string }
	expect(t, owner.do("POST", "/api/v1/settings/apikey/reveal", nil, &secret), http.StatusOK)
	if len(secret.Key) != 32 {
		t.Fatalf("key = %q", secret.Key)
	}

	bot := h.client()
	bot.key = secret.Key
	var status map[string]any
	expect(t, bot.do("GET", "/api/v1/system/status", nil, &status), http.StatusOK)
	if status["version"] != "test" {
		t.Fatalf("status = %v", status)
	}
	// Query-string key works too (some *arr clients use it).
	q := h.client()
	expect(t, q.do("GET", "/api/v1/system/status?apikey="+secret.Key, nil, nil), http.StatusOK)

	var fresh struct{ Key string }
	expect(t, owner.do("POST", "/api/v1/settings/apikey/regenerate", nil, &fresh), http.StatusOK)
	if fresh.Key == secret.Key {
		t.Fatal("key unchanged")
	}
	expect(t, bot.do("GET", "/api/v1/system/status", nil, nil), http.StatusUnauthorized)
	bot.key = fresh.Key
	expect(t, bot.do("GET", "/api/v1/system/status", nil, nil), http.StatusOK)

	// Neither key, nor the password, ever reached the logs.
	time.Sleep(50 * time.Millisecond)
	logs := h.logs.String()
	file, _ := os.ReadFile(filepath.Join(h.dir, "logs", "stayarrwhile.log"))
	for _, sink := range []string{logs, string(file)} {
		for _, s := range []string{secret.Key, fresh.Key, ownerPassword} {
			if strings.Contains(sink, s) {
				t.Fatalf("secret %q leaked into logs", s)
			}
		}
	}
	if !strings.Contains(logs, "API key regenerated") {
		t.Fatal("expected the regeneration to be logged (without the key)")
	}
}

func TestCSRFAndRoles(t *testing.T) {
	h := boot(t, t.TempDir())
	owner := h.client()
	createOwner(t, owner)

	// A state-changing request from another origin is refused.
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/settings/apikey/regenerate", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, err := owner.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	expect(t, resp, http.StatusForbidden)

	// A member can use the shell but not admin endpoints.
	ctx := context.Background()
	u, err := h.app.DB.Q.CreateUser(ctx, memberParams())
	if err != nil {
		t.Fatal(err)
	}
	tok, err := h.app.Auth.NewSession(ctx, u.ID, "127.0.0.1", "test")
	if err != nil {
		t.Fatal(err)
	}
	member := h.client()
	member.http.Jar.SetCookies(mustURL(h.srv.URL), []*http.Cookie{{Name: "stayarr_session", Value: tok, Path: "/"}})
	expect(t, member.do("GET", "/api/v1/system/summary", nil, nil), http.StatusOK)
	expect(t, member.do("GET", "/api/v1/settings/general", nil, nil), http.StatusForbidden)
	expect(t, member.do("POST", "/api/v1/settings/apikey/reveal", nil, nil), http.StatusForbidden)
	expect(t, member.do("GET", "/api/v1/system/schedules", nil, nil), http.StatusForbidden)
}

func TestGeneralSettingsPersist(t *testing.T) {
	dir := t.TempDir()
	h := boot(t, dir)
	c := h.client()
	createOwner(t, c)

	var resp struct {
		Settings map[string]map[string]any
		SavedAt  int64
	}
	expect(t, c.do("GET", "/api/v1/settings/general", nil, &resp), http.StatusOK)
	if resp.SavedAt != 0 || resp.Settings["server"]["port"].(float64) != 6262 {
		t.Fatalf("defaults = %+v", resp)
	}
	resp.Settings["interface"]["accent"] = "teal"
	resp.Settings["server"]["publicUrl"] = "not a url"
	var prob struct{ Fields []struct{ Field string } }
	expect(t, c.do("PUT", "/api/v1/settings/general", resp.Settings, &prob), http.StatusUnprocessableEntity)
	if len(prob.Fields) != 1 || prob.Fields[0].Field != "server.publicUrl" {
		t.Fatalf("fields = %+v", prob)
	}
	resp.Settings["server"]["publicUrl"] = "https://stayarr.home.lan"
	expect(t, c.do("PUT", "/api/v1/settings/general", resp.Settings, &resp), http.StatusOK)

	h.shutdown()
	h2 := boot(t, dir)
	var after struct {
		Settings map[string]map[string]any
		SavedAt  int64
	}
	expect(t, c.on(h2).do("GET", "/api/v1/settings/general", nil, &after), http.StatusOK)
	if after.Settings["interface"]["accent"] != "teal" || after.SavedAt == 0 {
		t.Fatalf("after restart = %+v", after)
	}
	var sum map[string]any
	expect(t, c.on(h2).do("GET", "/api/v1/system/summary", nil, &sum), http.StatusOK)
	if sum["ui"].(map[string]any)["accent"] != "teal" {
		t.Fatalf("summary ui = %v", sum["ui"])
	}
}

func TestSchedulesAndLiveJobProgress(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)

	var list []map[string]any
	expect(t, c.do("GET", "/api/v1/system/schedules", nil, &list), http.StatusOK)
	if len(list) != 14 || list[0]["kind"] != "rss_sync" || list[13]["kind"] != "selftest" { // phase 9: health_checks, update_check; v0.3.2: file_facts
		t.Fatalf("schedules = %v", list)
	}
	var upd map[string]any
	expect(t, c.do("PATCH", "/api/v1/system/schedules/rss_sync", map[string]any{"intervalS": 1800, "enabled": true}, &upd), http.StatusOK)
	if upd["intervalS"].(float64) != 1800 {
		t.Fatalf("updated = %v", upd)
	}
	expect(t, c.do("PATCH", "/api/v1/system/schedules/rss_sync", map[string]any{"intervalS": 61, "enabled": true}, nil), http.StatusUnprocessableEntity)

	// Open the SSE stream, then run the self-test and watch it progress.
	req, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/events", nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req = req.WithContext(ctx)
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}

	var job map[string]any
	expect(t, c.do("POST", "/api/v1/system/schedules/selftest/run", nil, &job), http.StatusAccepted)
	id := job["id"].(float64)

	sc := bufio.NewScanner(resp.Body)
	var progress []float64
	heartbeat := false
	for sc.Scan() {
		line := sc.Text()
		if line == ": heartbeat" {
			heartbeat = true
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok {
			continue
		}
		var ev struct {
			Type string
			Data map[string]any
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Type != "job.progress" || ev.Data["id"].(float64) != id {
			continue
		}
		progress = append(progress, ev.Data["progress"].(float64))
		if ev.Data["status"] == "done" {
			break
		}
	}
	if len(progress) < 5 || progress[len(progress)-1] != 1 {
		t.Fatalf("progress over SSE = %v", progress)
	}
	if !heartbeat {
		t.Log("no heartbeat seen (stream finished quickly)")
	}

	var after map[string]any
	expect(t, c.do("GET", "/api/v1/system/jobs/"+jsonNum(id), nil, &after), http.StatusOK)
	if after["status"] != "done" || !strings.Contains(after["message"].(string), "12 of 12") {
		t.Fatalf("job after = %v", after)
	}
}

func TestWebAppServing(t *testing.T) {
	h := boot(t, t.TempDir())
	c := h.client()
	createOwner(t, c)

	req, _ := http.NewRequest("GET", h.srv.URL+"/settings/general", nil)
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(b), `<meta name="stayarr-base" content="">`) {
		t.Fatalf("index not served with base: %s", b)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("csp = %q", csp)
	}
	resp = c.do("GET", "/assets/app-abc.js", nil, nil)
	expect(t, resp, http.StatusOK)
	if !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset cache = %q", resp.Header.Get("Cache-Control"))
	}
	expect(t, c.do("GET", "/assets/missing.js", nil, nil), http.StatusNotFound)
	var prob map[string]any
	expect(t, c.do("GET", "/api/v1/nope", nil, &prob), http.StatusNotFound)
	if prob["title"] == nil {
		t.Fatalf("api 404 isn't a problem: %v", prob)
	}
}

// shippedDefinitions is the checkout's indexer-definitions folder: the
// definitions that ship beside the program, as the image has them.
func shippedDefinitions() string {
	abs, _ := filepath.Abs(filepath.Join("..", "..", "indexer-definitions"))
	return abs
}
