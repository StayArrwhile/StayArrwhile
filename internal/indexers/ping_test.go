package indexers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stayarrwhile/stayarrwhile/internal/clock"
	"github.com/stayarrwhile/stayarrwhile/internal/httpx"
	"github.com/stayarrwhile/stayarrwhile/internal/indexers/flaresolverr"
	"github.com/stayarrwhile/stayarrwhile/internal/testfakes"
)

// pingService is a service with only what the ping needs: a clock and a
// solver whose address the test sets.
func pingService(addr *string) (*Service, *clock.Fake) {
	c := clock.NewFake(time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC))
	s := &Service{Clock: c}
	s.FlareSolverr = &flaresolverr.Solver{HTTP: httpx.NewClient(0, true), Now: c.Now,
		Config: func(context.Context) flaresolverr.Config { return flaresolverr.Config{URL: *addr} }}
	s.ping.wait = 300 * time.Millisecond
	return s, c
}

// The Add indexer screen's FlareSolverr check (item 62): three states, from
// a GET of FlareSolverr's root, never a page to solve.
func TestPingFlareSolverr(t *testing.T) {
	fs := testfakes.NewFlareSolverr()
	t.Cleanup(fs.Close)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"msg":"Welcome to nginx"}`))
	}))
	t.Cleanup(other.Close)
	hang := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-hang:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(hang) })
	closed := testfakes.RefusedURL(t)

	for _, c := range []struct {
		name, addr, state, version, cause string
	}{
		{"not set up", "", PingNotSetUp, "", ""},
		{"answering", fs.URL, PingAnswering, "3.3.21", ""},
		{"stopped", closed, PingNotAnswering, "", "connection refused"},
		{"something else", other.URL, PingNotAnswering, "", "something else answers there"},
		{"no answer", slow.URL, PingNotAnswering, "", "no answer in"},
	} {
		t.Run(c.name, func(t *testing.T) {
			addr := c.addr
			s, _ := pingService(&addr)
			p := s.PingFlareSolverr(context.Background())
			if p.State != c.state || p.Version != c.version || !strings.HasPrefix(p.Cause, c.cause) || (c.cause == "" && p.Cause != "") {
				t.Errorf("ping = %+v, want %s %q %q", p, c.state, c.version, c.cause)
			}
			if c.addr != "" && p.URL != c.addr {
				t.Errorf("url %q, want %q", p.URL, c.addr)
			}
		})
	}
	if n := fs.CallCount(); n != 0 {
		t.Errorf("the ping asked FlareSolverr to solve %d pages", n)
	}
}

// The answer is kept for PingKeep, and asked again after that, or at once
// when the address changes or the options are saved.
func TestPingFlareSolverrKept(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"msg":"FlareSolverr is ready!","version":"3.3.21"}`))
	}))
	t.Cleanup(srv.Close)
	second := httptest.NewServer(srv.Config.Handler)
	t.Cleanup(second.Close)
	addr := srv.URL
	s, clk := pingService(&addr)
	ctx := context.Background()
	for range 3 {
		if p := s.PingFlareSolverr(ctx); p.State != PingAnswering {
			t.Fatalf("ping %+v", p)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("%d requests within %s, want 1", hits.Load(), PingKeep)
	}
	clk.Advance(PingKeep + time.Second)
	s.PingFlareSolverr(ctx)
	if hits.Load() != 2 {
		t.Errorf("%d requests after %s, want 2", hits.Load(), PingKeep)
	}
	addr = second.URL
	if p := s.PingFlareSolverr(ctx); p.URL != second.URL || hits.Load() != 3 {
		t.Errorf("a new address wasn't asked: %+v, %d requests", p, hits.Load())
	}
}
