package flaresolverr_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

func setup(t *testing.T, timeout time.Duration) (*testfakes.FlareSolverr, *testfakes.Challenge, *httptest.Server, *flaresolverr.Solver) {
	t.Helper()
	ch := &testfakes.Challenge{Clearance: "clear-123", UserAgent: "Mozilla/5.0 (FakeBrowser)",
		Next: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte("results for " + r.URL.Query().Get("q")))
		})}
	site := httptest.NewServer(ch)
	t.Cleanup(site.Close)
	fs := testfakes.NewFlareSolverr()
	t.Cleanup(fs.Close)
	fs.Protect(site.URL, ch)
	s := &flaresolverr.Solver{HTTP: &http.Client{}, Config: func(context.Context) flaresolverr.Config {
		return flaresolverr.Config{URL: fs.URL, Timeout: timeout, SessionTTL: 30 * time.Minute}
	}}
	return fs, ch, site, s
}

func get(t *testing.T, c *http.Client, u string) (string, error) {
	t.Helper()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
	resp, err := c.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return string(b), nil
}

func TestResolvesThroughFlareSolverr(t *testing.T) {
	fs, ch, site, s := setup(t, 5*time.Second)
	c := &http.Client{Transport: s.Transport(http.DefaultTransport, true)}
	body, err := get(t, c, site.URL+"/search?q=northlight")
	if err != nil || body != "results for northlight" {
		t.Fatalf("first request: %q %v", body, err)
	}
	// The second request reuses the session: no new solve.
	body, err = get(t, c, site.URL+"/search?q=wren")
	if err != nil || body != "results for wren" {
		t.Fatalf("second request: %q %v", body, err)
	}
	if fs.CallCount() != 1 || ch.BlockedCount() != 1 {
		t.Errorf("solves %d, blocked %d; want 1 and 1", fs.CallCount(), ch.BlockedCount())
	}
	st := s.Stats()
	if st.Solves != 1 || st.ActiveHosts != 1 || st.Version != "3.3.21" {
		t.Errorf("stats %+v", st)
	}
	if v, err := s.Ping(context.Background()); err != nil || v != "3.3.21" {
		t.Errorf("ping %q %v", v, err)
	}
}

func TestTimeoutIsReportedClearly(t *testing.T) {
	fs, _, site, s := setup(t, 300*time.Millisecond)
	fs.SetDelay(2 * time.Second)
	c := &http.Client{Transport: s.Transport(http.DefaultTransport, true)}
	start := time.Now()
	_, err := get(t, c, site.URL+"/search?q=x")
	var te *flaresolverr.TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("want a TimeoutError, got %v", err)
	}
	if !strings.Contains(err.Error(), "FlareSolverr didn't solve the browser challenge within 0.3 s") {
		t.Errorf("message: %s", err)
	}
	if !strings.Contains(err.Error(), "check FlareSolverr is running") {
		t.Errorf("message has no next step: %s", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %s", time.Since(start))
	}
	if st := s.Stats(); st.Failures != 1 || st.LastError == "" {
		t.Errorf("stats %+v", st)
	}
	if got := (&flaresolverr.TimeoutError{After: 60 * time.Second}).Error(); !strings.HasPrefix(got, "FlareSolverr didn't solve the browser challenge within 60 s") {
		t.Errorf("message %q", got)
	}
}

func TestChallengeWithoutFlareSolverr(t *testing.T) {
	_, _, site, s := setup(t, time.Second)
	c := &http.Client{Transport: s.Transport(http.DefaultTransport, false)}
	_, err := get(t, c, site.URL+"/")
	var ce *flaresolverr.ChallengeError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "turn on FlareSolverr") {
		t.Fatalf("got %v", err)
	}
}

func TestNotConfiguredAndUnreachable(t *testing.T) {
	_, _, site, _ := setup(t, time.Second)
	none := &flaresolverr.Solver{HTTP: &http.Client{}, Config: func(context.Context) flaresolverr.Config { return flaresolverr.Config{} }}
	c := &http.Client{Transport: none.Transport(http.DefaultTransport, true)}
	if _, err := get(t, c, site.URL+"/"); !errors.Is(err, flaresolverr.ErrNotConfigured) {
		t.Errorf("not configured: %v", err)
	}
	dead := testfakes.RefusedURL(t)
	gone := &flaresolverr.Solver{HTTP: &http.Client{}, Config: func(context.Context) flaresolverr.Config { return flaresolverr.Config{URL: dead} }}
	if _, err := gone.Ping(context.Background()); err == nil || !strings.Contains(err.Error(), "didn't answer") {
		t.Errorf("unreachable: %v", err)
	}
}

func TestIsChallenge(t *testing.T) {
	cf := http.Header{"Server": {"cloudflare"}}
	cases := []struct {
		status int
		h      http.Header
		body   string
		want   bool
	}{
		{503, cf, "<html><head><title>Just a moment...</title>", true},
		{403, cf, "<title>Attention Required! | Cloudflare</title>", true},
		{403, http.Header{"Server": {"ddos-guard"}}, "", true},
		{503, http.Header{"Server": {"nginx"}}, "<title>Just a moment...</title>", false},
		{200, cf, "<title>Just a moment...</title>", false},
		{429, cf, "rate limited", false},
	}
	for i, c := range cases {
		if got := flaresolverr.IsChallenge(c.status, c.h, []byte(c.body)); got != c.want {
			t.Errorf("case %d: %v", i, got)
		}
	}
}

// queueClock counts what the queue tells a search.
type queueClock struct {
	mu            sync.Mutex
	waits, goings int
}

func (q *queueClock) Waiting() { q.mu.Lock(); q.waits++; q.mu.Unlock() }
func (q *queueClock) Going()   { q.mu.Lock(); q.goings++; q.mu.Unlock() }

// TestOneChallengeAtATime is item 67's queue: with one slot, three solves
// go to FlareSolverr one after another; the two that wait are counted in
// Stats while they do and tell their search's QueueClock when they start
// and stop waiting, so the wait isn't counted against the indexer.
func TestOneChallengeAtATime(t *testing.T) {
	fs, _, site, s := setup(t, 10*time.Second)
	fs.SetDelay(150 * time.Millisecond)
	var wg sync.WaitGroup
	clocks := []*queueClock{{}, {}, {}}
	for i := range clocks {
		wg.Add(1)
		go func(q *queueClock) {
			defer wg.Done()
			if _, err := s.Solve(flaresolverr.WithQueueClock(context.Background(), q), site.URL+"/"); err != nil {
				t.Error(err)
			}
		}(clocks[i])
	}
	sawQueue := 0
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline) && sawQueue < 2; time.Sleep(10 * time.Millisecond) {
		if st := s.Stats(); st.Queued > sawQueue {
			sawQueue = st.Queued
		}
	}
	wg.Wait()
	if fs.MostAtOnce() != 1 {
		t.Errorf("FlareSolverr had %d at once, want 1", fs.MostAtOnce())
	}
	if sawQueue != 2 {
		t.Errorf("Stats().Queued peaked at %d, want 2", sawQueue)
	}
	waited := 0
	for _, q := range clocks {
		if q.waits != q.goings || q.waits > 1 {
			t.Errorf("queue clock: %d waits, %d goings", q.waits, q.goings)
		}
		waited += q.waits
	}
	if waited != 2 {
		t.Errorf("%d searches waited, want 2", waited)
	}
	if st := s.Stats(); st.Queued != 0 || st.Solving != 0 || st.Solves != 3 {
		t.Errorf("after: %+v", st)
	}
}
