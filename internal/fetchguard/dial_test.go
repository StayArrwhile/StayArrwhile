package fetchguard

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// noInterfaces stands for a machine whose own prefixes are all in the
// listed ranges.
func noInterfaces() ([]netip.Prefix, error) { return nil, nil }

// closeSignal is a connection that says when it is closed.
type closeSignal struct {
	net.Conn
	once   sync.Once
	closed chan struct{}
}

func (c *closeSignal) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// A name's addresses are tried in turn: the next starts when one fails, or
// after a moment without an answer, and the first to connect wins. One
// that never answers doesn't hold the fetch up, and is stopped; one that
// connects too late is closed.
func TestTheDiallerFallsBackBetweenAddresses(t *testing.T) {
	t.Parallel()
	srv := server(t, "public")
	fetch := func(t *testing.T, first func(ctx context.Context) (net.Conn, error)) (string, error) {
		t.Helper()
		ts := &Transports{Interfaces: noInterfaces, Resolve: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("2001:db8::1"), netip.MustParseAddr("192.0.2.10")}, nil
		}}
		base := http.DefaultTransport.(*http.Transport).Clone()
		base.Proxy = nil
		base.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			if strings.HasPrefix(addr, "[2001:db8::1]:") {
				return first(ctx)
			}
			return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
		}
		// Five seconds is far more than the fallback needs, and far less
		// than the dial's own timeout, which a dialler without one waits.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://dual.test/x", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := (&http.Client{Transport: ts.For(base)}).Do(req)
		if err != nil {
			return "", err
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return string(b), nil
	}

	t.Run("the first never answers", func(t *testing.T) {
		stopped := make(chan struct{})
		body, err := fetch(t, func(ctx context.Context) (net.Conn, error) {
			<-ctx.Done()
			close(stopped)
			return nil, ctx.Err()
		})
		if err != nil || body != "public" {
			t.Fatalf("%q %v, want the second address's answer", body, err)
		}
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
			t.Fatal("the dial that never answered wasn't stopped")
		}
	})
	t.Run("the first fails", func(t *testing.T) {
		body, err := fetch(t, func(context.Context) (net.Conn, error) { return nil, errors.New("connection refused") })
		if err != nil || body != "public" {
			t.Fatalf("%q %v, want the second address's answer", body, err)
		}
	})
	t.Run("the first connects too late", func(t *testing.T) {
		closed := make(chan struct{})
		body, err := fetch(t, func(ctx context.Context) (net.Conn, error) {
			<-ctx.Done() // the other has won; connect all the same
			c, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				return nil, err
			}
			return &closeSignal{Conn: c, closed: closed}, nil
		})
		if err != nil || body != "public" {
			t.Fatalf("%q %v, want the second address's answer", body, err)
		}
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Fatal("the connection that came too late wasn't closed")
		}
	})
}

// An address inside one of this machine's own network prefixes is this
// machine or its own network, whatever its range: its public address and
// that network, its global IPv6 address and its IPv6 neighbours. A prefix
// as wide as a whole address family is no network, and is left out.
func TestThisMachinesOwnPrefixesAreLocal(t *testing.T) {
	t.Parallel()
	var reads atomic.Int32
	ts := &Transports{
		Resolve: names(map[string]string{"me.test": "203.0.113.9", "neighbour.test": "2001:db8:1::5", "far.test": "2001:db8:2::5",
			"elsewhere.test": "198.51.100.7"}),
		Interfaces: func() ([]netip.Prefix, error) {
			reads.Add(1)
			return []netip.Prefix{netip.MustParsePrefix("203.0.113.9/24"), netip.MustParsePrefix("2001:db8:1::1/64"),
				netip.MustParsePrefix("0.0.0.0/0"), netip.MustParsePrefix("::/0")}, nil
		},
	}
	var mu sync.Mutex
	var dialled []string
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.Proxy = nil
	base.DialContext = func(_ context.Context, _, addr string) (net.Conn, error) {
		mu.Lock()
		dialled = append(dialled, addr)
		mu.Unlock()
		return nil, errors.New("recorded")
	}
	rt := ts.For(base)
	for _, c := range []struct {
		link  string
		local bool
	}{
		{"http://me.test/x", true},
		{"http://203.0.113.200/x", true},
		{"http://neighbour.test/x", true},
		{"http://[2001:db8:1::77]/x", true},
		{"http://far.test/x", false},
		{"http://elsewhere.test/x", false},
	} {
		mu.Lock()
		dialled = nil
		mu.Unlock()
		_, err := get(t, rt, c.link)
		mu.Lock()
		reached := len(dialled) > 0
		mu.Unlock()
		if errors.Is(err, ErrLocal) != c.local || reached == c.local {
			t.Errorf("%s: %v, dialled %v; want local %v", c.link, err, dialled, c.local)
		}
	}
	// The service's own address, set up here, is reached all the same.
	mu.Lock()
	dialled = nil
	mu.Unlock()
	if _, err := get(t, ts.For(base, "http://203.0.113.9"), "http://203.0.113.9/x"); errors.Is(err, ErrLocal) || len(dialled) != 1 {
		t.Errorf("the service's own address on this machine: %v, dialled %v", err, dialled)
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("this machine's prefixes were read %d times, want once while they're fresh", n)
	}
}

// Behind a proxy, the proxy is dialled only for a request that goes
// through it: a handed link to the proxy's own address is refused like any
// other local one. A host that can't be looked up is refused, saying why.
func TestTheProxysAddressIsOnlyForWhatGoesThroughIt(t *testing.T) {
	t.Parallel()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "via proxy") }))
	t.Cleanup(proxy.Close)
	pu, _ := url.Parse(proxy.URL)
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.Proxy = func(r *http.Request) (*url.URL, error) {
		if h := r.URL.Hostname(); h == "localhost" || h == "127.0.0.1" || h == "::1" {
			return nil, nil // as the environment's proxy settings leave loopback
		}
		return pu, nil
	}
	ts := &Transports{Interfaces: noInterfaces, Resolve: names(map[string]string{"public.test": "192.0.2.10"})}
	rt := ts.For(base)
	if body, err := get(t, rt, "http://public.test/x.torrent"); err != nil || body != "via proxy" {
		t.Fatalf("a public link through the proxy: %q %v", body, err)
	}
	if body, err := get(t, rt, proxy.URL+"/anything"); !errors.Is(err, ErrLocal) {
		t.Fatalf("a link to the proxy's own address: %q %v, want ErrLocal", body, err)
	}
	if _, err := get(t, rt, "http://nowhere.test/x.torrent"); err == nil || !strings.Contains(err.Error(), "can't be looked up here") {
		t.Fatalf("a host that can't be looked up, through the proxy: %v", err)
	}
}
