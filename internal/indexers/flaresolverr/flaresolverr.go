// Package flaresolverr gets indexer sites past browser challenges
// (Cloudflare and DDoS-Guard "checking your browser" pages) through a
// FlareSolverr server the owner runs. When a response is a challenge, the
// page is solved once in FlareSolverr's browser, and its cookies and
// User-Agent are kept for the session time and sent with later requests.
package flaresolverr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Config is the owner's FlareSolverr settings.
type Config struct {
	URL        string        // e.g. http://flaresolverr:8191
	Timeout    time.Duration // how long FlareSolverr may take per challenge
	SessionTTL time.Duration // how long solved cookies are reused
	// Slots is how many challenges StayArrwhile sends FlareSolverr at once
	// (default 1: it opens pages one browser at a time, so more only queue
	// inside it and time out together; v0.4.0, item 67).
	Slots int
}

// Stats are what the Indexers screen shows.
type Stats struct {
	Solves       int       `json:"solves"`
	Failures     int       `json:"failures"`
	AvgMs        int64     `json:"avgMs"`
	LastAt       time.Time `json:"lastAt"`
	LastMs       int64     `json:"lastMs"`
	LastHost     string    `json:"lastHost"`
	LastError    string    `json:"lastError"`
	LastErrorAt  time.Time `json:"lastErrorAt"`
	Version      string    `json:"version"`
	ActiveHosts  int       `json:"activeHosts"`
	SessionUntil time.Time `json:"sessionUntil"`
	// Unreachable is why the last call found FlareSolverr not answering
	// at all ("connection refused"; "" once it answers again).
	Unreachable string `json:"unreachable,omitempty"`
	// Solving and Queued are the challenges being solved now and the ones
	// waiting their turn in StayArrwhile's own queue (v0.4.0, item 67).
	Solving int `json:"solving"`
	Queued  int `json:"queued"`
}

// Solver talks to FlareSolverr and caches solutions per host.
type Solver struct {
	// HTTP calls FlareSolverr itself (its own timeout is set per call).
	HTTP *http.Client
	// Config reads the current settings ("" URL = not set up).
	Config func(ctx context.Context) Config
	Now    func() time.Time

	mu    sync.Mutex
	cache map[string]solution
	stats Stats
	// The queue: solving now, waiting, and a signal for each free slot.
	solving, queued int
	free            chan struct{}
}

// QueueClock is told when a request starts and stops waiting in the
// FlareSolverr queue, so the wait can be left out of the indexer's search
// time (item 67). An indexer search puts one in its context.
type QueueClock interface {
	Waiting()
	Going()
}

type clockKey struct{}

// WithQueueClock attaches c to ctx.
func WithQueueClock(ctx context.Context, c QueueClock) context.Context {
	return context.WithValue(ctx, clockKey{}, c)
}

// acquire waits for a free slot (in order of arrival, near enough), telling
// ctx's QueueClock while it waits. It returns the release.
func (s *Solver) acquire(ctx context.Context, slots int) (func(), error) {
	if slots < 1 {
		slots = 1
	}
	qc, _ := ctx.Value(clockKey{}).(QueueClock)
	waited := false
	s.mu.Lock()
	for s.solving >= slots {
		if !waited {
			waited = true
			s.queued++
			if qc != nil {
				qc.Waiting()
			}
		}
		if s.free == nil {
			s.free = make(chan struct{})
		}
		free := s.free
		s.mu.Unlock()
		select {
		case <-free:
		case <-ctx.Done():
			s.mu.Lock()
			s.queued--
			s.mu.Unlock()
			if qc != nil {
				qc.Going()
			}
			return nil, ctx.Err()
		}
		s.mu.Lock()
	}
	if waited {
		s.queued--
	}
	s.solving++
	s.mu.Unlock()
	if waited && qc != nil {
		qc.Going()
	}
	return func() {
		s.mu.Lock()
		s.solving--
		if s.free != nil {
			close(s.free) // wake every waiter; the first to get the lock goes
			s.free = nil
		}
		s.mu.Unlock()
	}, nil
}

type solution struct {
	cookies []*http.Cookie
	ua      string
	until   time.Time
}

// ErrNotConfigured means the indexer uses FlareSolverr but none is set up.
var ErrNotConfigured = errors.New("FlareSolverr isn't set up: add its address under Settings · Indexers")

// TimeoutError is a challenge FlareSolverr didn't solve in time.
type TimeoutError struct{ After time.Duration }

func (e *TimeoutError) Error() string {
	return fmt.Sprintf("FlareSolverr didn't solve the browser challenge within %s, so the request was skipped: check FlareSolverr is running, or give it longer under Settings · Indexers", roundSecs(e.After))
}

// UnreachableError is FlareSolverr not answering at all (stopped, or the
// address is wrong) when a site showed its browser check (v0.2.5).
type UnreachableError struct {
	URL   string
	Cause string // "connection refused", "no such host" …
}

func (e *UnreachableError) Error() string {
	return fmt.Sprintf("needs FlareSolverr to get past the site's browser check, but FlareSolverr at %s isn't answering (%s): "+
		"start FlareSolverr, or check its address under Settings · Indexers", e.URL, e.Cause)
}

// NotFlareSolverrError is something other than FlareSolverr answering at
// its address (Ping).
type NotFlareSolverrError struct{ URL string }

func (e *NotFlareSolverrError) Error() string { return e.URL + " answered, but it isn't FlareSolverr" }

// Cause says in a few words why a call to FlareSolverr failed
// ("connection refused", "no such host", "no answer").
func Cause(err error) string {
	var nf *NotFlareSolverrError
	if errors.As(err, &nf) {
		return "something else answers there"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "no answer"
	}
	return cause(unwrapURL(err))
}

// URL is FlareSolverr's address as set up ("" when it isn't).
func (s *Solver) URL(ctx context.Context) string { return s.cfg(ctx).URL }

// cause says in a few words why a call to FlareSolverr failed.
func cause(err error) string {
	msg := strings.ToLower(err.Error())
	if errors.Is(err, syscall.ECONNREFUSED) || strings.Contains(msg, "actively refused") {
		return "connection refused" // Windows words it differently
	}
	for _, c := range []string{"connection refused", "no such host", "connection reset", "network is unreachable", "no route to host", "i/o timeout"} {
		if strings.Contains(msg, c) {
			return c
		}
	}
	return "no answer"
}

// ChallengeError is a challenge on an indexer that doesn't use FlareSolverr.
type ChallengeError struct{ Host string }

func (e *ChallengeError) Error() string {
	return e.Host + " is behind a browser challenge: turn on FlareSolverr for this indexer"
}

func roundSecs(d time.Duration) string {
	if d <= 0 {
		return "the time allowed"
	}
	if d < time.Second {
		return fmt.Sprintf("%.1f s", d.Seconds())
	}
	return fmt.Sprintf("%d s", int(d.Round(time.Second)/time.Second))
}

func (s *Solver) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Solver) cfg(ctx context.Context) Config {
	c := Config{}
	if s.Config != nil {
		c = s.Config(ctx)
	}
	if c.Timeout <= 0 {
		c.Timeout = 60 * time.Second
	}
	if c.SessionTTL <= 0 {
		c.SessionTTL = 30 * time.Minute
	}
	if c.Slots <= 0 {
		c.Slots = 1
	}
	c.URL = strings.TrimRight(strings.TrimSpace(c.URL), "/")
	return c
}

// Stats returns a copy of the solver's counters.
func (s *Solver) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.stats
	st.Solving, st.Queued = s.solving, s.queued
	now := s.now()
	for _, sol := range s.cache {
		if sol.until.After(now) {
			st.ActiveHosts++
			if sol.until.After(st.SessionUntil) {
				st.SessionUntil = sol.until
			}
		}
	}
	return st
}

// Forget drops cached solutions (after the endpoint changes).
func (s *Solver) Forget() {
	s.mu.Lock()
	s.cache = nil
	s.mu.Unlock()
}

type request struct {
	Cmd        string `json:"cmd"`
	URL        string `json:"url,omitempty"`
	MaxTimeout int64  `json:"maxTimeout,omitempty"`
}

type response struct {
	Status   string `json:"status"`
	Message  string `json:"message"`
	Version  string `json:"version"`
	Solution struct {
		URL     string `json:"url"`
		Status  int    `json:"status"`
		Cookies []struct {
			Name     string  `json:"name"`
			Value    string  `json:"value"`
			Domain   string  `json:"domain"`
			Path     string  `json:"path"`
			Expires  float64 `json:"expires"`
			HTTPOnly bool    `json:"httpOnly"`
			Secure   bool    `json:"secure"`
		} `json:"cookies"`
		UserAgent string `json:"userAgent"`
		Response  string `json:"response"`
	} `json:"solution"`
}

// Ping checks FlareSolverr answers and returns its version.
func (s *Solver) Ping(ctx context.Context) (string, error) {
	c := s.cfg(ctx)
	if c.URL == "" {
		return "", ErrNotConfigured
	}
	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, c.URL+"/", nil)
	if err != nil {
		return "", fmt.Errorf("FlareSolverr's address isn't valid: %w", err)
	}
	resp, err := s.HTTP.Do(req) //nolint:gosec // the owner's FlareSolverr address, through the SSRF-guarded client
	if err != nil {
		return "", fmt.Errorf("FlareSolverr at %s didn't answer: %w", c.URL, unwrapURL(err))
	}
	defer func() { _ = resp.Body.Close() }()
	var r struct {
		Msg     string `json:"msg"`
		Version string `json:"version"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&r); err != nil || !strings.Contains(strings.ToLower(r.Msg), "flaresolverr") {
		return "", &NotFlareSolverrError{URL: c.URL}
	}
	s.mu.Lock()
	s.stats.Version = r.Version
	s.mu.Unlock()
	return r.Version, nil
}

func unwrapURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// Solve asks FlareSolverr to open target and returns its cookies and
// User-Agent; they are cached for the session time.
func (s *Solver) Solve(ctx context.Context, target string) (time.Duration, error) {
	c := s.cfg(ctx)
	if c.URL == "" {
		return 0, ErrNotConfigured
	}
	u, err := url.Parse(target)
	if err != nil {
		return 0, err
	}
	// One challenge at a time by default: FlareSolverr opens pages one
	// browser at a time, so the rest wait here, not inside it (item 67).
	release, err := s.acquire(ctx, c.Slots)
	if err != nil {
		return 0, err
	}
	defer release()
	body, _ := json.Marshal(request{Cmd: "request.get", URL: target, MaxTimeout: c.Timeout.Milliseconds()})
	cctx, cancel := context.WithTimeout(ctx, c.Timeout+10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodPost, c.URL+"/v1", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	resp, err := s.HTTP.Do(req) //nolint:gosec // the owner's FlareSolverr address, through the SSRF-guarded client
	took := time.Since(start)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return took, s.failed(u.Host, &TimeoutError{After: c.Timeout})
		}
		if ctx.Err() != nil {
			return took, ctx.Err() // the search gave up: not FlareSolverr's doing
		}
		return took, s.failed(u.Host, &UnreachableError{URL: c.URL, Cause: cause(unwrapURL(err))})
	}
	defer func() { _ = resp.Body.Close() }()
	var r response
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&r); err != nil {
		return took, s.failed(u.Host, fmt.Errorf("FlareSolverr's answer couldn't be read: %w", err))
	}
	if !strings.EqualFold(r.Status, "ok") {
		msg := strings.TrimPrefix(r.Message, "Error: ")
		if strings.Contains(strings.ToLower(msg), "timeout") {
			return took, s.failed(u.Host, &TimeoutError{After: c.Timeout})
		}
		return took, s.failed(u.Host, fmt.Errorf("FlareSolverr couldn't solve the challenge: %s", msg))
	}
	sol := solution{ua: r.Solution.UserAgent, until: s.now().Add(c.SessionTTL)}
	for _, ck := range r.Solution.Cookies {
		sol.cookies = append(sol.cookies, &http.Cookie{Name: ck.Name, Value: ck.Value}) //nolint:gosec // a cookie we send, not one we set
	}
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[string]solution{}
	}
	s.cache[u.Host] = sol
	st := &s.stats
	st.AvgMs = (st.AvgMs*int64(st.Solves) + took.Milliseconds()) / int64(st.Solves+1)
	st.Solves++
	st.LastAt, st.LastMs, st.LastHost = s.now(), took.Milliseconds(), u.Host
	st.Unreachable = ""
	if r.Version != "" {
		st.Version = r.Version
	}
	s.mu.Unlock()
	return took, nil
}

func (s *Solver) failed(host string, err error) error {
	s.mu.Lock()
	s.stats.Failures++
	s.stats.LastError, s.stats.LastErrorAt, s.stats.LastHost = err.Error(), s.now(), host
	s.stats.Unreachable = ""
	var ue *UnreachableError
	if errors.As(err, &ue) {
		s.stats.Unreachable = ue.Cause
	}
	s.mu.Unlock()
	return err
}

func (s *Solver) cached(host string) (solution, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sol, ok := s.cache[host]
	if !ok || !sol.until.After(s.now()) {
		return solution{}, false
	}
	return sol, true
}

func (s *Solver) drop(host string) {
	s.mu.Lock()
	delete(s.cache, host)
	s.mu.Unlock()
}

// IsChallenge reports whether a response is a browser-challenge page.
func IsChallenge(status int, h http.Header, body []byte) bool {
	if status != http.StatusForbidden && status != http.StatusServiceUnavailable && status != http.StatusTooManyRequests {
		return false
	}
	server := strings.ToLower(h.Get("Server"))
	b := strings.ToLower(string(body))
	if strings.Contains(server, "cloudflare") || h.Get("cf-mitigated") == "challenge" {
		for _, m := range []string{"<title>just a moment...</title>", "<title>access denied</title>", "attention required! | cloudflare",
			"cf-browser-verification", "challenge-running", "cf_chl_opt", "<title>one more step</title>"} {
			if strings.Contains(b, m) {
				return true
			}
		}
		return h.Get("cf-mitigated") == "challenge"
	}
	return strings.Contains(server, "ddos-guard") || strings.Contains(b, "<title>ddos-guard</title>")
}

// Transport wraps base. enabled reports whether the request's indexer
// uses FlareSolverr; without it a challenge becomes a *ChallengeError.
func (s *Solver) Transport(base http.RoundTripper, enabled bool) http.RoundTripper {
	return &transport{s: s, base: base, enabled: enabled}
}

type transport struct {
	s       *Solver
	base    http.RoundTripper
	enabled bool
}

// CloseIdleConnections passes through, so a client can drop kept-alive
// connections that went dead (httpx.Do does after a request got no answer).
func (t *transport) CloseIdleConnections() {
	if c, ok := t.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	host := req.URL.Host
	r1 := req
	if t.enabled {
		if sol, ok := t.s.cached(host); ok {
			r1 = withSolution(req, sol)
		}
	}
	resp, err := t.base.RoundTrip(r1)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusServiceUnavailable && resp.StatusCode != http.StatusTooManyRequests {
		return resp, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if !IsChallenge(resp.StatusCode, resp.Header, body) {
		return resp, nil
	}
	if !t.enabled {
		return nil, &ChallengeError{Host: host}
	}
	t.s.drop(host)
	target := req.URL.Scheme + "://" + req.URL.Host + "/"
	if req.Method == http.MethodGet {
		target = req.URL.String()
	}
	if _, err := t.s.Solve(req.Context(), target); err != nil {
		return nil, err
	}
	sol, ok := t.s.cached(host)
	if !ok {
		return nil, errors.New("FlareSolverr solved the challenge but gave no cookies")
	}
	r2 := withSolution(req, sol)
	if req.GetBody != nil {
		b, err := req.GetBody()
		if err != nil {
			return nil, err
		}
		r2.Body = b
	}
	resp2, err := t.base.RoundTrip(r2)
	if err != nil {
		return nil, err
	}
	if resp2.StatusCode == http.StatusForbidden || resp2.StatusCode == http.StatusServiceUnavailable {
		b2, _ := io.ReadAll(io.LimitReader(resp2.Body, 256<<10))
		_ = resp2.Body.Close()
		resp2.Body = io.NopCloser(bytes.NewReader(b2))
		if IsChallenge(resp2.StatusCode, resp2.Header, b2) {
			t.s.drop(host)
			return nil, t.s.failed(host, errors.New("the site still showed its browser challenge after FlareSolverr solved it"))
		}
	}
	return resp2, nil
}

func withSolution(req *http.Request, sol solution) *http.Request {
	r := req.Clone(req.Context())
	if sol.ua != "" {
		r.Header.Set("User-Agent", sol.ua)
	}
	for _, c := range sol.cookies {
		r.AddCookie(c)
	}
	return r
}
