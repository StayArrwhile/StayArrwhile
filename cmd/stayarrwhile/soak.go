package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

// soak drives a fresh StayArrwhile against the dev fakes for a long run
// (phase 9's soak item) and samples it: memory, goroutines, the database,
// and how long the pages a browser reads take. It sets the install up
// first (owner, TMDB, an indexer, a client, a few films and series), keeps
// a live-updates stream open like a browser tab, and appends one CSV row
// per sample to <dir>/samples.csv. Only the server and the fakes are
// contacted. `stayarrwhile soak-report --dir <dir>` judges the result.
func soak(args []string) error {
	fset := flag.NewFlagSet("soak", flag.ContinueOnError)
	base := fset.String("url", "http://stayarrwhile:6262", "the StayArrwhile under test")
	fakesHost := fset.String("fakes", "fakes", "host name of the dev fakes, as the server reaches them")
	dir := fset.String("dir", "/soak", "where samples.csv and the owner password go")
	every := fset.Duration("every", 5*time.Minute, "time between samples")
	hours := fset.Float64("hours", 168, "how long to run (168 = 7 days)")
	if err := fset.Parse(args); err != nil {
		return err
	}
	if err := os.MkdirAll(*dir, 0o750); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	jar, _ := cookiejar.New(nil)
	c := &soakClient{base: *base, http: &http.Client{Jar: jar, Timeout: 30 * time.Second}}
	logf := func(format string, a ...any) {
		fmt.Printf("%s %s\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, a...))
	}

	logf("waiting for %s", *base)
	for {
		if err := c.do(ctx, "GET", "/api/v1/health", nil, nil); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	if err := soakSetup(ctx, c, *fakesHost, *dir, logf); err != nil {
		return fmt.Errorf("set up the install: %w", err)
	}

	// A browser tab: the live-updates stream, reconnecting like EventSource.
	var events, reconnects atomic.Int64
	go func() {
		for ctx.Err() == nil {
			req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/events", nil)
			sc := &http.Client{Jar: c.http.Jar}
			resp, err := sc.Do(req)
			if err == nil {
				rd := bufio.NewScanner(resp.Body)
				for rd.Scan() {
					if bytes.HasPrefix(rd.Bytes(), []byte("event: ")) {
						events.Add(1)
					}
				}
				_ = resp.Body.Close()
			}
			if ctx.Err() == nil {
				reconnects.Add(1)
				time.Sleep(3 * time.Second)
			}
		}
	}()

	path := filepath.Join(*dir, "samples.csv")
	_, statErr := os.Stat(path)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o640) //nolint:gosec // the results folder
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	w := csv.NewWriter(f)
	if errors.Is(statErr, os.ErrNotExist) {
		_ = w.Write([]string{"at", "uptime_s", "memory_current", "memory_anon", "go_sys", "goroutines", "db_bytes", "wal_bytes",
			"jobs_running", "jobs_queued", "failed_today", "events", "sse_reconnects", "slowest_ms", "slowest_path", "errors"})
		w.Flush()
	}
	pages := []string{"/api/v1/system/summary", "/api/v1/overview", "/api/v1/films?sort=added&limit=120", "/api/v1/series",
		"/api/v1/forecast", "/api/v1/queue", "/api/v1/history?limit=50", "/api/v1/system/health", "/api/v1/system/backups",
		"/api/v1/system/logs?limit=300"}
	end := time.Now().Add(time.Duration(*hours * float64(time.Hour)))
	logf("soak running until %s, one sample every %s → %s", end.UTC().Format(time.RFC3339), *every, path)
	for {
		var slowest time.Duration
		slowPath, errs := "", 0
		for _, p := range pages {
			t0 := time.Now()
			if err := c.do(ctx, "GET", p, nil, nil); err != nil {
				errs++
				logf("GET %s: %v", p, err)
			}
			if d := time.Since(t0); d > slowest {
				slowest, slowPath = d, p
			}
		}
		var st struct {
			UptimeS         int64 `json:"uptimeS"`
			MemoryBytes     int64 `json:"memoryBytes"`
			MemoryAnonBytes int64 `json:"memoryAnonBytes"`
			GoSysBytes      int64 `json:"goSysBytes"`
			Goroutines      int   `json:"goroutines"`
			DbSizeBytes     int64 `json:"dbSizeBytes"`
			DbWalBytes      int64 `json:"dbWalBytes"`
			Queue           struct {
				Running, Queued, FailedToday int
			} `json:"queue"`
		}
		if err := c.do(ctx, "GET", "/api/v1/system/status", nil, &st); err != nil {
			errs++
			logf("status: %v", err)
		}
		row := []string{time.Now().UTC().Format(time.RFC3339), i64(st.UptimeS), i64(st.MemoryBytes), i64(st.MemoryAnonBytes), i64(st.GoSysBytes),
			strconv.Itoa(st.Goroutines), i64(st.DbSizeBytes), i64(st.DbWalBytes), strconv.Itoa(st.Queue.Running), strconv.Itoa(st.Queue.Queued),
			strconv.Itoa(st.Queue.FailedToday), i64(events.Load()), i64(reconnects.Load()), i64(slowest.Milliseconds()), slowPath, strconv.Itoa(errs)}
		_ = w.Write(row)
		w.Flush()
		logf("mem %s MB (anon %s MB, go %s MB) · %d goroutines · db %s MB · slowest %d ms %s · %d errors",
			mb(st.MemoryBytes), mb(st.MemoryAnonBytes), mb(st.GoSysBytes), st.Goroutines, mb(st.DbSizeBytes), slowest.Milliseconds(), slowPath, errs)
		if time.Now().After(end) {
			logf("soak finished; run: stayarrwhile soak-report --dir %s", *dir)
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(*every):
		}
	}
}

func i64(n int64) string { return strconv.FormatInt(n, 10) }
func mb(n int64) string  { return fmt.Sprintf("%.1f", float64(n)/(1<<20)) }

type soakClient struct {
	base string
	http *http.Client
}

// The dev fakes' own test credentials (cmd/stayarrwhile/fakes.go), not secrets.
const (
	fakeTMDBKey    = "fake-tmdb-key-0000000000000000" //nolint:gosec // a fake's test key
	fakeTorznabKey = "fake-torznab-key"               //nolint:gosec // a fake's test key
	fakeQBitPass   = "fake-qbit-pass"                 //nolint:gosec // a fake's test password
)

func (c *soakClient) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", c.base)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s: %.200s", method, path, resp.Status, b)
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// soakSetup makes the fresh install busy the way a household's is: an
// owner, TMDB, one torrent indexer and qBittorrent (all fakes), films and
// series that RSS, searches, imports, subtitles and refreshes keep working
// on. A restarted soak signs in with the saved password instead.
func soakSetup(ctx context.Context, c *soakClient, fakes, dir string, logf func(string, ...any)) error {
	pwPath := filepath.Join(dir, "owner-password")
	var setup struct {
		NeedsOwner bool `json:"needsOwner"`
	}
	if err := c.do(ctx, "GET", "/api/v1/setup/status", nil, &setup); err != nil {
		return err
	}
	if !setup.NeedsOwner {
		pw, err := os.ReadFile(pwPath) //nolint:gosec // the results folder
		if err != nil {
			return fmt.Errorf("the install is set up but %s is missing: %w", pwPath, err)
		}
		err = c.do(ctx, "POST", "/api/v1/auth/login", map[string]string{"username": "owner", "password": string(pw)}, nil)
		logf("signed in to the existing install")
		return err
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	pw := "soak-" + hex.EncodeToString(b)
	if err := os.WriteFile(pwPath, []byte(pw), 0o600); err != nil {
		return err
	}
	if err := c.do(ctx, "POST", "/api/v1/setup/owner", map[string]any{"displayName": "H", "username": "owner", "password": pw}, nil); err != nil {
		return err
	}
	var paths struct {
		Media json.RawMessage `json:"media"`
	}
	if err := c.do(ctx, "GET", "/api/v1/setup/paths", nil, &paths); err != nil {
		return err
	}
	steps := []struct {
		method, path string
		body         any
	}{
		{"PUT", "/api/v1/setup/paths", map[string]any{"roots": []map[string]string{{"kind": "tv", "path": "/media/tv"}, {"kind": "film", "path": "/media/films"},
			{"kind": "music", "path": "/media/music"}}, "media": paths.Media, "createMissing": true}},
		{"POST", "/api/v1/setup/complete", map[string]any{"libraryChoice": "empty"}},
		{"PUT", "/api/v1/settings/tmdb", map[string]any{"apiKey": fakeTMDBKey}},
		{"POST", "/api/v1/indexers", map[string]any{"name": "Harbour", "kind": "torznab", "url": "http://" + fakes + ":7703", "apiKey": fakeTorznabKey,
			"priority": 25, "enabled": true, "enableRss": true, "enableSearch": true, "categories": []int{2000}}},
		{"POST", "/api/v1/clients", map[string]any{"kind": "qbittorrent", "name": "qBittorrent", "host": fakes, "port": 7705, "username": "admin",
			"secret": fakeQBitPass, "category": "stayarr-films", "enabled": true, "removeCompleted": false}},
	}
	for _, s := range steps {
		if err := c.do(ctx, s.method, s.path, s.body, nil); err != nil {
			return err
		}
	}
	var profiles []struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	if err := c.do(ctx, "GET", "/api/v1/profiles", nil, &profiles); err != nil {
		return err
	}
	sort.Slice(profiles, func(i, j int) bool { return profiles[i].Name == "Any" })
	anyProfile := profiles[0].ID
	for _, id := range []int{812001, 812002, 812003, 812004, 812007, 812008} {
		if err := c.do(ctx, "POST", "/api/v1/films", map[string]any{"tmdbId": id, "profileId": anyProfile, "monitored": true, "search": true}, nil); err != nil {
			logf("add film %d: %v", id, err)
		}
	}
	for _, id := range []int{91001, 91002, 91004} {
		if err := c.do(ctx, "POST", "/api/v1/series", map[string]any{"tmdbId": id, "profileId": anyProfile, "monitored": true, "monitor": "all", "search": true}, nil); err != nil {
			logf("add series %d: %v", id, err)
		}
	}
	logf("set up: owner (password in %s), TMDB, Harbour (torznab), qBittorrent, 6 films, 3 series — all fakes", pwPath)
	return nil
}

// soakReport reads samples.csv and judges the run: no goroutine leak
// (the last day's peak against the first day's after start-up) and
// memory under 150 MB (anonymous memory, without the page cache, which
// the kernel can always take back), with memory.current shown too.
func soakReport(args []string) error {
	fset := flag.NewFlagSet("soak-report", flag.ContinueOnError)
	dir := fset.String("dir", "/soak", "the folder soak wrote to")
	if err := fset.Parse(args); err != nil {
		return err
	}
	f, err := os.Open(filepath.Join(*dir, "samples.csv")) //nolint:gosec // the results folder
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return err
	}
	if len(rows) < 3 {
		return errors.New("fewer than two samples so far")
	}
	type sample struct {
		at                  time.Time
		cur, anon, gosys    int64
		goroutines, errs    int
		slowMs, db, uptimeS int64
	}
	var ss []sample
	for _, r := range rows[1:] {
		at, _ := time.Parse(time.RFC3339, r[0])
		n := func(i int) int64 { v, _ := strconv.ParseInt(r[i], 10, 64); return v }
		ss = append(ss, sample{at: at, uptimeS: n(1), cur: n(2), anon: n(3), gosys: n(4), goroutines: int(n(5)), db: n(6), slowMs: n(13), errs: int(n(15))})
	}
	first, last := ss[0], ss[len(ss)-1]
	span := last.at.Sub(first.at)
	day := func(from, to time.Duration) (maxG int, maxAnon, maxCur int64) {
		for _, s := range ss {
			d := s.at.Sub(first.at)
			if d >= from && d < to {
				maxG = max(maxG, s.goroutines)
				maxAnon = max(maxAnon, s.anon)
				maxCur = max(maxCur, s.cur)
			}
		}
		return
	}
	g1, a1, c1 := day(time.Hour, 25*time.Hour)
	gN, aN, cN := day(span-24*time.Hour, span+time.Second)
	var peakAnon, peakCur, peakGo int64
	var errs int
	var restarts int
	for i, s := range ss {
		peakAnon, peakCur, peakGo = max(peakAnon, s.anon), max(peakCur, s.cur), max(peakGo, s.gosys)
		errs += s.errs
		if i > 0 && s.uptimeS < ss[i-1].uptimeS {
			restarts++
		}
	}
	fmt.Printf("samples: %d over %s (%s → %s)\n", len(ss), span.Round(time.Minute), first.at.Format(time.RFC3339), last.at.Format(time.RFC3339))
	fmt.Printf("goroutines: first day peak %d, last day peak %d\n", g1, gN)
	fmt.Printf("memory (anon, no page cache): first day peak %s MB, last day peak %s MB, overall peak %s MB\n", mb(a1), mb(aN), mb(peakAnon))
	fmt.Printf("memory.current (with page cache): first day peak %s MB, last day peak %s MB, overall peak %s MB\n", mb(c1), mb(cN), mb(peakCur))
	fmt.Printf("go runtime from the OS: overall peak %s MB · database now %s MB\n", mb(peakGo), mb(last.db))
	fmt.Printf("errors while sampling: %d · server restarts seen: %d\n", errs, restarts)
	ok := true
	if span < 7*24*time.Hour-30*time.Minute {
		fmt.Printf("NOT YET: %s of 7 days\n", span.Round(time.Minute))
		ok = false
	}
	if gN > g1+10 {
		fmt.Printf("FAIL: goroutines grew (%d → %d)\n", g1, gN)
		ok = false
	}
	if peakAnon >= 150<<20 {
		fmt.Printf("FAIL: memory reached %s MB\n", mb(peakAnon))
		ok = false
	}
	if aN > a1+a1/2+(16<<20) {
		fmt.Printf("FAIL: memory grew (%s → %s MB)\n", mb(a1), mb(aN))
		ok = false
	}
	if restarts > 0 {
		fmt.Printf("FAIL: the server restarted %d times\n", restarts)
		ok = false
	}
	if ok {
		fmt.Println("PASS: 7 days, no goroutine growth, memory stable and under 150 MB")
		return nil
	}
	return errors.New("the soak hasn't passed (see above)")
}
