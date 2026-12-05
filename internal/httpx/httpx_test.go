package httpx

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func get(t *testing.T, ctx context.Context, url string) *http.Request {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return req
}

// v0.2.5, field notes item 49: the time a request waits for the limiter doesn't count
// against the site's own answer time. Here the limiter (1 a second, burst
// 1) holds the second request about a second; the site answers each in
// 600 ms, inside its 800 ms answer time. Before, one 1.5 s deadline for
// both covered the wait too, and the second "didn't answer in time".
func TestLimiterWaitNotCountedAsAnswerTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond)
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(10*time.Second, false)
	l := NewLimiter(1, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = WithAnswerTime(ctx, 800*time.Millisecond)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, err := Do(c, l, "ix:1", get(t, ctx, srv.URL))
			if err == nil {
				_, err = io.ReadAll(resp.Body)
				_ = resp.Body.Close()
			}
			errs[i] = err
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("request %d: %v", i, err)
		}
	}
}

// A connection used moments ago that gets no answer isn't tried again:
// the site is slow, not the connection dead.
func TestRecentConnectionNotRetried(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) > 1 {
			<-r.Context().Done()
			return
		}
		_, _ = w.Write([]byte("ok"))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(10*time.Second, false)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ctx = WithAnswerTime(ctx, 300*time.Millisecond)
	resp, err := Do(c, nil, "", get(t, ctx, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if _, err := Do(c, nil, "", get(t, ctx, srv.URL)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("%d calls, want 2 (no retry)", n)
	}
}

// A site that takes the request and never answers gives a NoAnswerError
// after the answer time, which still reads as a deadline.
func TestNoAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(srv.Close)
	ctx := WithAnswerTime(context.Background(), 300*time.Millisecond)
	start := time.Now()
	_, err := Do(NewClient(10*time.Second, false), nil, "", get(t, ctx, srv.URL))
	var na *NoAnswerError
	if !errors.As(err, &na) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
	// A fresh connection that doesn't answer isn't retried.
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Errorf("took %s", d)
	}
}

// v0.2.5, field notes item 49: a kept-alive connection that went dead while idle (a
// router or VPN dropped it without telling either end) swallows the next
// request, which hung until the search's deadline. The request is now
// tried once more on a new connection, within the caller's deadline.
func TestDeadKeptAliveConnectionRetried(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	var conns atomic.Int32
	go func() {
		for {
			cn, err := ln.Accept()
			if err != nil {
				return
			}
			conns.Add(1)
			go func(cn net.Conn) {
				defer cn.Close()
				br := bufio.NewReader(cn)
				// Answer one request, keep the connection open, then
				// ignore everything that arrives on it.
				req, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				_ = req.Body.Close()
				_, _ = io.WriteString(cn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: keep-alive\r\n\r\nok")
				_, _ = io.Copy(io.Discard, cn)
			}(cn)
		}
	}()
	url := "http://" + ln.Addr().String() + "/"
	c := NewClient(10*time.Second, false)
	call := func() error {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		resp, err := Do(c, nil, "", get(t, WithAnswerTime(ctx, 400*time.Millisecond), url))
		if err != nil {
			return err
		}
		_, _ = io.ReadAll(resp.Body)
		return resp.Body.Close()
	}
	old := staleAfter
	staleAfter = 200 * time.Millisecond
	t.Cleanup(func() { staleAfter = old })
	if err := call(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond) // the connection sits idle, and dies
	start := time.Now()
	if err := call(); err != nil {
		t.Fatalf("second call on the dead connection: %v", err)
	}
	if d := time.Since(start); d < 400*time.Millisecond || d > 1500*time.Millisecond {
		t.Errorf("second call took %s: one answer time, then a new connection", d)
	}
	if n := conns.Load(); n != 2 {
		t.Errorf("%d connections, want 2", n)
	}
}

// A 429 pause that runs past the caller's deadline returns at once with
// when it ends, instead of sitting out the deadline.
func TestLimiterPausePastDeadline(t *testing.T) {
	l := NewLimiter(1, 2)
	until := time.Now().Add(time.Minute)
	l.BackOff("ix:1", until)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	err := l.Wait(ctx, "ix:1")
	var we *WaitError
	if !errors.As(err, &we) || !we.Until.Equal(until) {
		t.Fatalf("err %v", err)
	}
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("waited %s", d)
	}
}

// A 503 pauses the limiter only when the site says how long (Retry-After);
// a bare 503 is a server error like any other.
func TestBare503DoesNotPause(t *testing.T) {
	var withHeader atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if withHeader.Load() {
			w.Header().Set("Retry-After", "60")
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	l := NewLimiter(100, 100)
	c := NewClient(5*time.Second, false)
	_, err := Do(c, l, "k", get(t, context.Background(), srv.URL))
	var se *StatusError
	if !errors.As(err, &se) || se.RetryGiven {
		t.Fatalf("err %v", err)
	}
	if l.PausedUntil("k").After(time.Now()) {
		t.Error("a bare 503 paused the limiter")
	}
	withHeader.Store(true)
	_, err = Do(c, l, "k", get(t, context.Background(), srv.URL))
	if !errors.As(err, &se) || !se.RetryGiven || se.Retry != time.Minute {
		t.Fatalf("err %v", err)
	}
	if !l.PausedUntil("k").After(time.Now().Add(50 * time.Second)) {
		t.Error("a 503 with Retry-After didn't pause the limiter")
	}
}
