// Package httpx is the shared outbound HTTP client: timeouts, a per-host
// rate limiter, back-off on 429, a proper User-Agent and an SSRF guard for
// addresses the owner typed in (indexers, clients).
package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/time/rate"
)

// UserAgent identifies StayArrwhile to upstream services.
var UserAgent = "StayArrwhile/dev (+https://github.com/stayarrwhile/stayarrwhile)"

// SetVersion updates the User-Agent with the build version.
func SetVersion(v string) {
	UserAgent = "StayArrwhile/" + v + " (+https://github.com/stayarrwhile/stayarrwhile)"
}

// ErrBlockedAddress is returned when a URL resolves to a link-local or
// cloud-metadata address.
var ErrBlockedAddress = errors.New("that address is not allowed (link-local or cloud metadata)")

// blocked reports addresses StayArrwhile must never call.
func blocked(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	// AWS/GCP/Azure metadata live at 169.254.169.254 (link-local, caught
	// above) and fd00:ec2::254.
	return ip.Equal(net.ParseIP("fd00:ec2::254"))
}

func guardControl(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if blocked(net.ParseIP(host)) {
		return fmt.Errorf("%s: %w", host, ErrBlockedAddress)
	}
	return nil
}

// NewClient returns an HTTP client with a total timeout. guard enables the
// SSRF check for owner-entered URLs.
func NewClient(timeout time.Duration, guard bool) *http.Client {
	d := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if guard {
		d.Control = guardControl
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           d.DialContext,
		MaxIdleConns:          50,
		MaxIdleConnsPerHost:   8,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
	}
	return &http.Client{Timeout: timeout, Transport: tr, CheckRedirect: KeepSecretsHome(nil)}
}

// Limiter is a set of per-key token buckets with 429 back-off.
type Limiter struct {
	mu      sync.Mutex
	rps     float64
	burst   int
	buckets map[string]*rate.Limiter
	until   map[string]time.Time
	gaps    map[string]time.Duration
	// A key with its own gap takes turns (one request at a time) and waits
	// the gap after the previous answer ended (item 145).
	turns map[string]chan struct{}
	last  map[string]time.Time
}

// NewLimiter allows rps requests per second per key, with burst.
func NewLimiter(rps float64, burst int) *Limiter {
	return &Limiter{rps: rps, burst: burst, buckets: map[string]*rate.Limiter{}, until: map[string]time.Time{}, gaps: map[string]time.Duration{},
		turns: map[string]chan struct{}{}, last: map[string]time.Time{}}
}

// SetMinGap makes key wait at least gap between any two requests (a site's
// own rate rule, such as a Cardigann definition's requestDelay), when that
// is slower than the limiter's own rate; 0 goes back to the default. Field
// notes item 132, R8-2: the delay was kept only between the pages of one
// search, so searches, logins and downloads went out about a second apart.
func (l *Limiter) SetMinGap(key string, gap time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if gap <= time.Duration(float64(time.Second)/l.rps) {
		gap = 0
	}
	if l.gaps[key] == gap {
		return
	}
	if gap == 0 {
		delete(l.gaps, key)
	} else {
		l.gaps[key] = gap
	}
	delete(l.buckets, key) // made again, at the new rate, on the next Wait
}

// Wait blocks until key may send a request. Every Wait that returns nil
// must be followed by Done once the answer has come (Do does both).
func (l *Limiter) Wait(ctx context.Context, key string) error {
	l.mu.Lock()
	if gap := l.gaps[key]; gap > 0 {
		turn := l.turns[key]
		if turn == nil {
			turn = make(chan struct{}, 1)
			l.turns[key] = turn
		}
		l.mu.Unlock()
		return l.waitGap(ctx, key, gap, turn)
	}
	b, ok := l.buckets[key]
	if !ok {
		b = rate.NewLimiter(rate.Limit(l.rps), l.burst)
		l.buckets[key] = b
	}
	until := l.until[key]
	l.mu.Unlock()
	if d := time.Until(until); d > 0 {
		// A pause past the caller's deadline: say so now rather than sit
		// it out and report a timeout (v0.2.5).
		if dl, ok := ctx.Deadline(); ok && until.After(dl) {
			return &WaitError{Until: until}
		}
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	if err := b.Wait(ctx); err != nil {
		if ctx.Err() == nil {
			// rate: the turn would come after the deadline.
			return &WaitError{}
		}
		return err
	}
	return nil
}

// waitGap is Wait for a key with a site's own gap (item 145): the gap is
// timed from when the previous answer ended, not from when its request
// left, as MusicBrainz's limiter does (v0.2.3): a slow first answer let
// the next request reach the site early (282 ms of a 300 ms delay). It
// takes the key's turn, held until Done, so requests go one at a time.
func (l *Limiter) waitGap(ctx context.Context, key string, gap time.Duration, turn chan struct{}) error {
	gone := func() error {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &WaitError{} // the turn would come after the deadline
		}
		return ctx.Err()
	}
	select {
	case turn <- struct{}{}:
	case <-ctx.Done():
		return gone()
	}
	l.mu.Lock()
	next := l.last[key].Add(gap)
	if until := l.until[key]; until.After(next) {
		next = until
	}
	l.mu.Unlock()
	if d := time.Until(next); d > 0 {
		if dl, ok := ctx.Deadline(); ok && next.After(dl) {
			<-turn
			return &WaitError{Until: l.PausedUntil(key)}
		}
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			<-turn
			return gone()
		case <-t.C:
		}
	}
	return nil
}

// Done says key's answer has come (or the request failed): the next
// request to a key with its own gap waits the gap from now.
func (l *Limiter) Done(key string) {
	l.mu.Lock()
	turn := l.turns[key]
	if l.gaps[key] > 0 {
		l.last[key] = time.Now()
	}
	l.mu.Unlock()
	if turn == nil {
		return
	}
	select {
	case <-turn:
	default:
	}
}

// PausedUntil is when key's 429 pause ends (zero if none).
func (l *Limiter) PausedUntil(key string) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.until[key]
}

// WaitError means a request was never sent: the limiter would have held
// it past the caller's deadline. Until is when a 429 pause ends (zero
// when it is waiting for its turn among other requests).
type WaitError struct{ Until time.Time }

func (e *WaitError) Error() string {
	if e.Until.IsZero() {
		return "was busy with other searches, so it wasn't asked in time"
	}
	return "asked us to wait until " + e.Until.Local().Format("15:04:05") + ", so it wasn't asked"
}

type answerKey struct{}

// WithAnswerTime gives each request Do sends under ctx d to answer,
// counted from when it is sent (after any wait for the limiter), within
// whatever deadline ctx already has (v0.2.5).
func WithAnswerTime(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, answerKey{}, d)
}

func answerTime(ctx context.Context) time.Duration {
	d, _ := ctx.Value(answerKey{}).(time.Duration)
	return d
}

// NoAnswerError is a request the site took but didn't answer in its
// answer time. It reads as context.DeadlineExceeded.
type NoAnswerError struct{ After time.Duration }

func (e *NoAnswerError) Error() string {
	return "didn't answer within " + e.After.Round(100*time.Millisecond).String()
}

// Is makes errors.Is(err, context.DeadlineExceeded) hold.
func (e *NoAnswerError) Is(target error) bool { return target == context.DeadlineExceeded }

// BackOff pauses key until the given time (from a 429 Retry-After).
func (l *Limiter) BackOff(key string, until time.Time) {
	l.mu.Lock()
	if until.After(l.until[key]) {
		l.until[key] = until
	}
	l.mu.Unlock()
}

// RetryAfter parses a Retry-After header (seconds or HTTP date); def if absent.
func RetryAfter(h http.Header, def time.Duration) time.Duration {
	v := h.Get("Retry-After")
	if v == "" {
		return def
	}
	if s, err := strconv.Atoi(v); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return def
}

// StatusError is a non-2xx response, in plain words.
type StatusError struct {
	Code   int
	Status string
	Body   string
	Retry  time.Duration
	// RetryGiven: the answer had a Retry-After header.
	RetryGiven bool
}

func (e *StatusError) Error() string {
	switch e.Code {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("refused the request (%s); check the API key or password", e.Status)
	case http.StatusTooManyRequests:
		return fmt.Sprintf("is rate-limiting us (%s); retry in %s", e.Status, e.Retry.Round(time.Second))
	case http.StatusNotFound:
		return fmt.Sprintf("doesn't have that (%s)", e.Status)
	}
	if e.Code >= 500 {
		return fmt.Sprintf("had a server error (%s)", e.Status)
	}
	return fmt.Sprintf("answered %s", e.Status)
}

// Do sends req with the User-Agent, honouring the limiter (if any) and
// turning 429 (or a 503 with Retry-After) into a back-off. Non-2xx
// responses become *StatusError (the body is read and closed).
//
// Under WithAnswerTime the request gets its own answer time once it is
// sent. A GET that got no answer on a kept-alive connection is tried once
// more on a new connection, when the caller's deadline leaves room: a
// connection that went dead while idle swallows requests silently.
func Do(c *http.Client, l *Limiter, key string, req *http.Request) (*http.Response, error) {
	if l != nil {
		if err := l.Wait(req.Context(), key); err != nil {
			return nil, err
		}
		defer l.Done(key) // the answer has come, or the request failed
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", UserAgent)
	}
	var resp *http.Response
	var err error
	if d := answerTime(req.Context()); d > 0 {
		var stale bool
		resp, stale, err = send(c, req, d)
		var na *NoAnswerError
		if errors.As(err, &na) && stale && (req.Method == http.MethodGet || req.Method == http.MethodHead) && room(req.Context(), d) {
			c.CloseIdleConnections()
			resp, _, err = send(c, req, d)
		}
	} else {
		resp, err = c.Do(req) //nolint:gosec // callers pass configured hosts; owner-entered ones go through the SSRF-guarded dialer
	}
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()
	se := &StatusError{Code: resp.StatusCode, Status: resp.Status, Body: string(body)}
	se.RetryGiven = resp.Header.Get("Retry-After") != ""
	// A 429 always pauses; a 503 only when it says for how long (a bare
	// 503 is a busy or broken server, counted like any 5xx; v0.2.5).
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable && se.RetryGiven {
		se.Retry = RetryAfter(resp.Header, 30*time.Second)
		if l != nil {
			l.BackOff(key, time.Now().Add(se.Retry))
		}
	}
	return nil, se
}

// room reports whether ctx's deadline leaves at least d.
func room(ctx context.Context, d time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	dl, ok := ctx.Deadline()
	return !ok || time.Until(dl) >= d
}

// staleAfter is how long a kept-alive connection sits idle before a
// request on it that gets no answer is tried again on a new one: routers,
// VPNs and NAT drop idle connections without telling either end. A
// connection used moments ago is trusted (the site is just slow).
var staleAfter = 15 * time.Second

// send sends req with answer time d, and says whether it went out on a
// kept-alive connection that had been idle for staleAfter or more.
func send(c *http.Client, req *http.Request, d time.Duration) (*http.Response, bool, error) {
	ctx, cancel := context.WithTimeout(req.Context(), d)
	var stale atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { stale.Store(i.Reused && i.WasIdle && i.IdleTime >= staleAfter) }}
	r := req.Clone(httptrace.WithClientTrace(ctx, trace))
	if req.GetBody != nil {
		if b, err := req.GetBody(); err == nil {
			r.Body = b
		}
	}
	resp, err := c.Do(r) //nolint:gosec // callers pass configured hosts; owner-entered ones go through the SSRF-guarded dialer
	if err != nil {
		cancel()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) && req.Context().Err() == nil {
			return nil, stale.Load(), &NoAnswerError{After: d}
		}
		return nil, stale.Load(), err
	}
	resp.Body = &cancelBody{ReadCloser: resp.Body, cancel: cancel}
	return resp, stale.Load(), nil
}

// cancelBody ends a request's answer time when its body is closed.
type cancelBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (b *cancelBody) Close() error {
	err := b.ReadCloser.Close()
	b.cancel()
	return err
}

// Clear lifts a back-off for key (the owner retries now).
func (l *Limiter) Clear(key string) {
	l.mu.Lock()
	delete(l.until, key)
	l.mu.Unlock()
}

// Forget drops everything the limiter holds for key: its pause, its pace
// and its bucket (the thing behind key is gone; field notes item 132, R8-7).
func (l *Limiter) Forget(key string) {
	l.mu.Lock()
	delete(l.until, key)
	delete(l.gaps, key)
	delete(l.buckets, key)
	delete(l.turns, key)
	delete(l.last, key)
	l.mu.Unlock()
}

// Outcome remembers how the last real call to a service went, so health
// checks can report reachability without calling it again.
type Outcome struct {
	mu      sync.Mutex
	okAt    time.Time
	errAt   time.Time
	lastErr string
	calls   int64
}

// Record notes one call's result (err nil means it answered).
func (o *Outcome) Record(err error, at time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.calls++
	if err == nil {
		o.okAt = at
		return
	}
	o.errAt, o.lastErr = at, err.Error()
}

// OutcomeView is a snapshot of an Outcome.
type OutcomeView struct {
	Calls   int64
	OKAt    time.Time
	ErrAt   time.Time
	LastErr string
}

// Failing reports whether the latest call failed.
func (v OutcomeView) Failing() bool { return !v.ErrAt.IsZero() && v.ErrAt.After(v.OKAt) }

// View returns the snapshot.
func (o *Outcome) View() OutcomeView {
	o.mu.Lock()
	defer o.mu.Unlock()
	return OutcomeView{Calls: o.calls, OKAt: o.okAt, ErrAt: o.errAt, LastErr: o.lastErr}
}
